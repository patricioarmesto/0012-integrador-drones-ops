package channel

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Event es lo que baja por el WebSocket. Presence trae la lista completa: es
// corta, y así un aviso perdido se corrige con el siguiente.
type Event struct {
	Type    string   `json:"type"` // ready | message | presence
	Message *Message `json:"message,omitempty"`
	Online  []string `json:"online,omitempty"`
}

type client struct {
	user string
	send chan []byte
	drop context.CancelFunc
}

// Hub sabe quién está conectado. La presencia ES el conjunto de sockets
// abiertos: con una sola instancia no hace falta guardarla en otro lado. Con
// dos, cada una vería solo a los suyos y haría falta algo compartido.
type Hub struct {
	mu      sync.Mutex
	clients map[*client]struct{}
}

func NewHub() *Hub { return &Hub{clients: map[*client]struct{}{}} }

func (h *Hub) Broadcast(ms []Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range ms {
		h.toAll(Event{Type: "message", Message: &ms[i]})
	}
}

// toAll se llama con el mutex tomado y nunca espera: a quien no llega a leer se
// lo desconecta, y al reconectar pide el historial.
func (h *Hub) toAll(e Event) {
	b, err := json.Marshal(e)
	if err != nil {
		log.Printf("ws: %v", err)
		return
	}
	for c := range h.clients {
		select {
		case c.send <- b:
		default:
			c.drop()
		}
	}
}

func (h *Hub) join(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	// "ready" avisa que ya está suscripto. Recién ahí el navegador pide el
	// historial: al revés, lo que pase entre las dos cosas se perdería.
	b, _ := json.Marshal(Event{Type: "ready"})
	c.send <- b
	h.clients[c] = struct{}{}
	h.presence()
}

func (h *Hub) leave(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients, c)
	h.presence()
}

func (h *Hub) presence() {
	online := []string{}
	for c := range h.clients {
		online = append(online, c.user)
	}
	slices.Sort(online)
	h.toAll(Event{Type: "presence", Online: slices.Compact(online)}) // dos pestañas, una persona
}

// ServeWS atiende GET /ws?user=.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	user, ok := clean(r.URL.Query().Get("user"), maxUser)
	if !ok {
		http.Error(w, "user es obligatorio", http.StatusBadRequest)
		return
	}
	conn, err := websocket.Accept(w, r, nil) // rechaza otros orígenes
	if err != nil {
		log.Printf("ws: %v", err)
		return
	}
	defer conn.CloseNow()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Escribir es un POST: por el socket solo baja. CloseRead atiende los pong y
	// cancela el contexto cuando la otra punta se va.
	ctx = conn.CloseRead(ctx)

	c := &client{user: user, send: make(chan []byte, 64), drop: cancel}
	h.join(c)
	defer h.leave(c)
	ping := time.NewTicker(10 * time.Second)
	defer ping.Stop()
	for {
		var err error
		select {
		case <-ctx.Done():
			return
		case b := <-c.send:
			err = within(ctx, func(ctx context.Context) error { return conn.Write(ctx, websocket.MessageText, b) })
		case <-ping.C:
			// Un navegador que perdió la red no avisa que se fue.
			err = within(ctx, conn.Ping)
		}
		if err != nil {
			return
		}
	}
}

func within(ctx context.Context, fn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return fn(ctx)
}
