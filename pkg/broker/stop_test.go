package broker

import (
	"net"
	"sync"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
)

// Stop returns while clients leave, and disconnects those that stay: mochi's own shutdown locks
// its client list twice and waited for ever when a client left in between.
func TestStopWhileClientsLeave(t *testing.T) {
	for round := range 5 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().(*net.TCPAddr)
		_ = l.Close()
		b := New(&Config{Enabled: true, Port: addr.Port})
		if err := b.Start(); err != nil {
			t.Fatal(err)
		}
		lost := make(chan struct{})
		c := paho.NewClient(paho.NewClientOptions().AddBroker("tcp://" + addr.String()).SetClientID("stays").
			SetAutoReconnect(false).SetConnectionLostHandler(func(paho.Client, error) { close(lost) }))
		if tok := c.Connect(); !tok.WaitTimeout(5*time.Second) || tok.Error() != nil {
			t.Fatalf("connect: %v", tok.Error())
		}

		end := make(chan struct{})
		var wg sync.WaitGroup
		clients := b.server.Clients
		for range 8 {
			wg.Go(func() {
				for {
					select {
					case <-end:
						return
					default:
						clients.Delete("gone") // what a leaving client does to the list
					}
				}
			})
		}
		stopped := make(chan error, 1)
		go func() { stopped <- b.Stop() }()
		select {
		case err := <-stopped:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("round %d: Stop still waits after 5 s", round)
		}
		close(end)
		wg.Wait()
		select {
		case <-lost:
		case <-time.After(5 * time.Second):
			t.Fatal("the client is still connected after Stop")
		}
	}
}
