package fleet

import (
	"testing"
	"time"
)

func TestWatch(t *testing.T) {
	at := func(sec int) time.Time { return now.Add(time.Duration(sec) * time.Second) }
	mute := &Watch{started: now}
	if mute.Ready(at(39)) || !mute.Ready(at(40)) {
		t.Error("sin muestras tiene que empezar a los 40 s")
	}
	w := &Watch{started: now}
	w.Heard(at(20))
	w.Heard(at(23)) // solo cuenta la primera
	if w.Ready(at(24)) || !w.Ready(at(25)) {
		t.Error("con muestras tiene que empezar 5 s después de la primera")
	}
}
