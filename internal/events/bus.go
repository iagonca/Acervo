// Package events distribui avisos de mudança entre as partes do app.
//
// Os módulos publicam ("a fila mudou", "a sincronização terminou") e a
// interface repassa para o navegador por SSE, sem que um conheça o outro.
// Quem assina recebe por um canal com folga; se ficar para trás, os avisos
// excedentes são descartados em vez de travar quem publica. Isso é seguro
// porque cada aviso só diz "algo mudou em tal tópico": quem recebe busca o
// estado atual, e um aviso perdido é coberto pelo seguinte.
package events

import "sync"

// Event é um aviso de mudança num tópico ("homilies", "downloader"...).
type Event struct {
	Topic string
	Data  any
}

// Bus é o distribuidor. O valor zero está pronto para uso.
type Bus struct {
	mu          sync.Mutex
	subscribers map[chan Event]struct{}
}

// bufferSize é a folga de cada assinante antes de começar a descartar.
const bufferSize = 64

// Subscribe devolve um canal de eventos e a função que cancela a assinatura.
func (b *Bus) Subscribe() (<-chan Event, func()) {
	channel := make(chan Event, bufferSize)
	b.mu.Lock()
	if b.subscribers == nil {
		b.subscribers = map[chan Event]struct{}{}
	}
	b.subscribers[channel] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	return channel, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subscribers, channel)
			b.mu.Unlock()
			close(channel)
		})
	}
}

// Publish entrega o evento a todos os assinantes sem bloquear.
func (b *Bus) Publish(topic string, data any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for channel := range b.subscribers {
		select {
		case channel <- Event{Topic: topic, Data: data}:
		default:
		}
	}
}
