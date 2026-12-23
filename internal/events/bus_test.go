package events

import "testing"

func TestSubscribersReceiveAndCanLeave(t *testing.T) {
	var bus Bus
	first, cancelFirst := bus.Subscribe()
	second, cancelSecond := bus.Subscribe()
	defer cancelSecond()

	bus.Publish("downloader", 1)
	if (<-first).Topic != "downloader" || (<-second).Data != 1 {
		t.Fatal("assinantes não receberam o evento")
	}

	cancelFirst()
	cancelFirst() // cancelar de novo não quebra
	bus.Publish("homilies", 2)
	if _, open := <-first; open {
		t.Fatal("o canal de quem saiu deveria estar fechado")
	}
	if (<-second).Topic != "homilies" {
		t.Fatal("quem continuou assinando não recebeu")
	}
}

func TestSlowSubscriberDoesNotBlockPublisher(t *testing.T) {
	var bus Bus
	_, cancel := bus.Subscribe()
	defer cancel()
	// Ninguém lê: sem o descarte, o Publish travaria no aviso 65.
	for i := 0; i < bufferSize*3; i++ {
		bus.Publish("downloader", i)
	}
}
