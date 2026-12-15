package lua

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/broker"
)

// mqttTLSBroker: the test broker behind TLS with a certificate for example.com, as a
// broker on the internet; the pool trusts it.
func mqttTLSBroker(t *testing.T) (string, *x509.CertPool) {
	t.Helper()
	port, roots, _ := mqttTLSBrokerOf(t)
	return port, roots
}

func mqttTLSBrokerOf(t *testing.T) (string, *x509.CertPool, *broker.Broker) {
	t.Helper()
	b, brokerPort := startTestBroker(t)
	srv := httptest.NewUnstartedServer(nil)
	srv.StartTLS()
	certs, cert := srv.TLS.Certificates, srv.Certificate()
	srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: certs})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(brokerPort))
			if err != nil {
				_ = c.Close()
				continue
			}
			go func() { _, _ = io.Copy(b, c); _ = b.Close() }()
			go func() { _, _ = io.Copy(c, b); _ = c.Close() }()
		}
	}()
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port), roots, b
}

// mqttEngine: a plugin whose internet list has example.com, which resolves to the TLS broker
// and counts as the internet.
func mqttEngine(t *testing.T, id string) (*LuaEngine, string) {
	t.Helper()
	port, roots := mqttTLSBroker(t)
	engine := wsEngine(t, id, `{api = 2, limits = {internetHosts = {"example.com"}}}`)
	engine.PluginIO().mqttRoots = roots
	hm := engine.httpManager
	hm.isLocal = func(netip.Addr) bool { return false }
	hm.testResolve = map[string]string{"example.com": "127.0.0.1", "other.example.com": "127.0.0.1"}
	return engine, port
}

// A broker on the internet list: subscriptions made before the connection go on connect,
// messages come back with their topic, and close ends it (#341).
func TestPluginMQTTClient(t *testing.T) {
	engine, port := mqttEngine(t, "@t/tuya")
	if _, e := runPlugin(t, engine, "@t/tuya", `
		local p = Plugin:new("tuya")
		p.events = ""
		local mq = assert(p:mqttClient("mqtts://example.com:`+port+`", {clientId = "c1", username = "u", password = "secret"}))
		assert(mq:subscribe("smart/mb/in/#", 1))
		local _, early = mq:publish("smart/mb/in/x", "{}")
		p.early = tostring(early)
		mq:onConnect(function()
			p.events = p.events .. "connect," .. tostring(mq:isOpen()) .. ","
			assert(mq:publish("smart/mb/in/dev1", {dps = {["1"] = true}}))
		end)
		mq:onMessage(function(topic, payload)
			p.events = p.events .. topic .. "=" .. payload
			mq:close()
		end)
		p.mq = mq
	`); e != "nil" {
		t.Fatal(e)
	}
	mustLua(t, engine, `Plugin._lookup("@t/tuya").early`, "not connected: publish after onConnect")
	waitPlugin(t, engine, `Plugin._lookup("@t/tuya").events`, `connect,true,smart/mb/in/dev1={"dps":{"1":true}}`)
	waitHandles(t, engine.PluginIO(), 0)
	mustLua(t, engine, `tostring(Plugin._lookup("@t/tuya").mq:isOpen())`, "false")
}

// Refused before connecting: plain MQTT, a host off the list, a local address, wildcards to
// publish, a field too long; after DNS: a listed name on a local address.
func TestPluginMQTTClientRefused(t *testing.T) {
	engine, port := mqttEngine(t, "@t/r")
	for url, want := range map[string]string{
		"mqtt://example.com:1883":            "only MQTT over TLS",
		"ws://example.com/mqtt":              "only MQTT over TLS",
		"mqtts://other.example.com:" + port:  "other.example.com is not on the host list of @t/r",
		"mqtts://203.0.113.5:8883":           "203.0.113.5 is not on the host list",
		"mqtts://u:p@example.com:8883":       "not an mqtts://host:port URL",
		"http://example.com":                 "not an mqtts://host:port URL",
		"mqtts://example.com:" + port + "/x": "not an mqtts://host:port URL",
	} {
		r, e := runPlugin(t, engine, "@t/r", `
			local p = Plugin.getPlugin("@t/r") or Plugin:new("r")
			local mq, err = p:mqttClient("`+url+`")
			return tostring(mq) .. "|" .. tostring(err)
		`)
		if e != "nil" || !strings.Contains(r, want) {
			t.Errorf("%s: %s %s, want %q", url, r, e, want)
		}
	}
	engine.httpManager.isLocal = defaultIsLocal
	for _, ip := range []string{"192.168.1.5", "127.0.0.1", "[::1]", "[fe80::1]"} {
		if r, _ := runPlugin(t, engine, "@t/r", `return select(2, Plugin.getPlugin("@t/r"):mqttClient("mqtts://`+ip+`"))`); !strings.Contains(r, "not on the local network") {
			t.Errorf("%s: %s", ip, r)
		}
	}
	if r, _ := runPlugin(t, engine, "@t/r", `return select(2, Plugin.getPlugin("@t/r"):mqttClient("mqtts://example.com", {password = string.rep("x", 2000)}))`); !strings.Contains(r, "password: at most") {
		t.Errorf("a long password: %s", r)
	}

	// the listed name resolving to a local address
	if _, e := runPlugin(t, engine, "@t/r", `
		local p = Plugin.getPlugin("@t/r")
		local mq = assert(p:mqttClient("mqtts://example.com:`+port+`"))
		mq:onClose(function(reason) p.local_ = reason end)
	`); e != "nil" {
		t.Fatal(e)
	}
	waitPlugin(t, engine, `Plugin._lookup("@t/r").local_ ~= nil and Plugin._lookup("@t/r").local_:find('needs "lan"', 1, true) ~= nil`, "true")
}

// The broker's certificate is checked: one the system does not trust ends the connection.
func TestPluginMQTTClientChecksCertificate(t *testing.T) {
	engine, port := mqttEngine(t, "@t/c")
	engine.PluginIO().mqttRoots = nil
	if _, e := runPlugin(t, engine, "@t/c", `
		local p = Plugin:new("c")
		local mq = assert(p:mqttClient("mqtts://example.com:`+port+`"))
		mq:onConnect(function() p.why = "connected" end)
		mq:onClose(function(reason) p.why = reason end)
	`); e != "nil" {
		t.Fatal(e)
	}
	waitPlugin(t, engine, `Plugin._lookup("@t/c").why ~= nil and Plugin._lookup("@t/c").why:find("certificate", 1, true) ~= nil`, "true")
}

// Taking the host off the internet list closes the connection; topics are checked.
func TestPluginMQTTClientListWithdrawn(t *testing.T) {
	engine, port := mqttEngine(t, "@t/w")
	if _, e := runPlugin(t, engine, "@t/w", `
		local p = Plugin:new("w")
		p.mq = assert(p:mqttClient("mqtts://example.com:`+port+`"))
		p.mq:onConnect(function() p.open = true end)
		local _, bad = p.mq:subscribe("a/#/b")
		local _, qos = p.mq:subscribe("a/b", 2)
		p.bad = tostring(bad) .. "|" .. tostring(qos)
	`); e != "nil" {
		t.Fatal(e)
	}
	mustLua(t, engine, `Plugin._lookup("@t/w").bad`, `"a/#/b" is not a topic filter (+ for a whole level, # only at the end)|qos 2: 0 or 1`)
	waitPlugin(t, engine, `Plugin._lookup("@t/w").open`, "true")
	if r, _ := runPlugin(t, engine, "@t/w", `return select(2, Plugin.getPlugin("@t/w").mq:publish("a/+", "x"))`); !strings.Contains(r, "not a topic to publish on") {
		t.Errorf("publish to a filter: %s", r)
	}
	if _, err := engine.Execute(`__go_http_set_internet("@t/w", {"api.example.com"})`); err != nil {
		t.Fatal(err)
	}
	waitHandles(t, engine.PluginIO(), 0)
	if r, _ := runPlugin(t, engine, "@t/w", `return select(2, Plugin.getPlugin("@t/w").mq:publish("a/b", "x"))`); r != "connection closed" {
		t.Errorf("publish after the list changed: %s", r)
	}
}

// A packet whose header announces more than mqttPacketMax ends the connection before the
// client allocates it; smaller ones pass whole, also split across reads.
func TestMQTTLimitConn(t *testing.T) {
	read := func(chunks ...[]byte) error {
		a, b := net.Pipe()
		go func() {
			for _, c := range chunks {
				_, _ = b.Write(c)
			}
			_ = b.Close()
		}()
		c := &mqttLimitConn{Conn: a}
		_, err := io.ReadAll(c)
		return err
	}
	// PUBLISH with 3 bytes, a PINGRESP, then one of 200 bytes split in its length
	if err := read([]byte{0x30, 3, 'a', 'b', 'c', 0xd0, 0}, []byte{0x30, 0xc8}, []byte{0x01}, bytes.Repeat([]byte{'x'}, 200)); err != nil {
		t.Errorf("small packets: %v", err)
	}
	// 2 MB announced: 0x80 0x80 0x80 0x01
	if err := read([]byte{0x30, 0x80, 0x80, 0x80, 0x01}); !errors.Is(err, errMQTTPacketTooBig) {
		t.Errorf("a 2 MB packet: %v", err)
	}
	if err := read([]byte{0x30, 0xff, 0xff, 0xff, 0xff, 0x7f}); err == nil {
		t.Error("a five-byte length passed")
	}
}

// A connection closed while it connects (the plugin stopped) does not stay up at the broker.
func TestPluginMQTTClientClosedWhileConnecting(t *testing.T) {
	port, roots, b := mqttTLSBrokerOf(t)
	io, hm := NewPluginIO(), NewHTTPManager()
	io.mqttRoots = roots
	io.own = func(netip.Addr) bool { return false }
	hm.isLocal = func(netip.Addr) bool { return false }
	hm.testResolve = map[string]string{"example.com": "127.0.0.1"}
	for i := range 5 {
		id, err := io.OpenMQTT("@t/x", "mqtts://example.com:"+port, mqttOptions{clientID: "gone" + strconv.Itoa(i)}, func() dialPolicy { return hm.policy("@t/x") })
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(i) * 5 * time.Millisecond)
		h, _ := io.handle(id, "@t/x")
		io.close(h)
	}
	connected := func() int {
		n := 0
		for _, c := range b.GetClients() {
			if c.Connected && strings.HasPrefix(c.ID, "gone") {
				n++
			}
		}
		return n
	}
	for deadline := time.Now().Add(3 * time.Second); connected() > 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
	}
	time.Sleep(300 * time.Millisecond) // a connect that was still on its way
	if n := connected(); n > 0 {
		t.Errorf("%d connections closed while connecting stayed up", n)
	}
}

// stallBroker: a TLS broker that accepts the connection and then does what serve says, never
// acknowledging a publish (#341 review).
func stallBroker(t *testing.T, serve func(c net.Conn)) (string, *x509.CertPool) {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	srv.StartTLS()
	certs, cert := srv.TLS.Certificates, srv.Certificate()
	srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: certs})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = c.Close() })
			go func() {
				// CONNECT: type byte, length, body
				var b [1]byte
				if _, err := io.ReadFull(c, b[:]); err != nil {
					return
				}
				n, shift := 0, 0
				for {
					if _, err := io.ReadFull(c, b[:]); err != nil {
						return
					}
					n |= int(b[0]&0x7f) << shift
					shift += 7
					if b[0]&0x80 == 0 {
						break
					}
				}
				if _, err := io.CopyN(io.Discard, c, int64(n)); err != nil {
					return
				}
				_, _ = c.Write([]byte{0x20, 0x02, 0x00, 0x00}) // CONNACK accepted
				serve(c)
			}()
		}
	}()
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port), roots
}

func stallClient(t *testing.T, serve func(c net.Conn)) (*PluginIO, int) {
	t.Helper()
	port, roots := stallBroker(t, serve)
	pio, hm := NewPluginIO(), NewHTTPManager()
	t.Cleanup(pio.CloseAll)
	pio.mqttRoots = roots
	pio.own = func(netip.Addr) bool { return false }
	hm.isLocal = func(netip.Addr) bool { return false }
	hm.testResolve = map[string]string{"example.com": "127.0.0.1"}
	id, err := pio.OpenMQTT("@t/s", "mqtts://example.com:"+port, mqttOptions{clientID: "s"}, func() dialPolicy { return hm.policy("@t/s") })
	if err != nil {
		t.Fatal(err)
	}
	m, _ := pio.mqttHandle(id, "@t/s")
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		m.mu.Lock()
		open := m.open
		m.mu.Unlock()
		if open {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not connected")
		}
	}
	return pio, id
}

// A broker that takes nothing does not hold the caller: publishes queue, at most
// mqttPendingMax or mqttPendingBytes of them not acknowledged, the rest refused at once.
func TestPluginMQTTClientPendingLimit(t *testing.T) {
	pio, id := stallClient(t, func(c net.Conn) { select {} })
	start := time.Now()
	for i := range mqttPendingMax {
		if err := pio.PublishMQTT(id, "@t/s", "a/b", []byte("x"), 1, false); err != nil {
			t.Fatalf("publish %d: %v", i, err)
		}
	}
	if err := pio.PublishMQTT(id, "@t/s", "a/b", []byte("x"), 1, false); err == nil || !strings.Contains(err.Error(), "not sent or acknowledged") {
		t.Errorf("publish past the limit: %v", err)
	}
	if err := pio.SubscribeMQTT(id, "@t/s", "c/#", 1, true); err != nil {
		t.Errorf("subscribe: %v", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("the caller waited %s", d)
	}

	pio2, id2 := stallClient(t, func(c net.Conn) { select {} })
	big := bytes.Repeat([]byte{'x'}, 600<<10)
	if err := pio2.PublishMQTT(id2, "@t/s", "a/b", big, 1, false); err != nil {
		t.Fatal(err)
	}
	if err := pio2.PublishMQTT(id2, "@t/s", "a/b", big, 1, false); err == nil || !strings.Contains(err.Error(), "not sent or acknowledged") {
		t.Errorf("past %d pending bytes: %v", mqttPendingBytes, err)
	}
}

// Messages the plugin does not take in time end the connection with a reason instead of
// being dropped one by one.
func TestPluginMQTTClientQueueFullCloses(t *testing.T) {
	publish := func(topic string, payload []byte) []byte {
		body := append([]byte{byte(len(topic) >> 8), byte(len(topic))}, topic...)
		body = append(body, payload...)
		head := []byte{0x30}
		for n := len(body); ; {
			b := byte(n & 0x7f)
			n >>= 7
			if n > 0 {
				head = append(head, b|0x80)
				continue
			}
			head = append(head, b)
			break
		}
		return append(head, body...)
	}
	flood := make(chan struct{}) // after stallClient saw the connection open, or it may close first
	pio, id := stallClient(t, func(c net.Conn) {
		<-flood
		for range 6 {
			if _, err := c.Write(publish("smart/x", bytes.Repeat([]byte{'x'}, 900<<10))); err != nil {
				return
			}
		}
		select {}
	})
	close(flood)
	h, _ := pio.handle(id, "@t/s") // no Lua: nothing takes the queue after the first events
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		h.q.mu.Lock()
		var why string
		for _, e := range h.q.events {
			why += e.err
		}
		h.q.mu.Unlock()
		if strings.Contains(why, "wait for the plugin") {
			return
		}
	}
	t.Error("a full queue did not end the connection")
}

// The queue counts a message's topic and each event, so empty or topic-only events are not free.
func TestPluginIOQueueCountsEvents(t *testing.T) {
	var q ioQueue
	q.wake = make(chan struct{}, 1)
	if q.push(ioEvent{what: "message", ip: strings.Repeat("t", pluginIOQueueBytes)}, false) {
		t.Error("a topic over the limit queued")
	}
	n := 0
	for q.push(ioEvent{what: "connect"}, false) {
		n++
	}
	if n != pluginIOQueueBytes/ioEventCost {
		t.Errorf("%d empty events queued, want %d", n, pluginIOQueueBytes/ioEventCost)
	}
	if !q.push2(ioEvent{err: "closed"}, false, true) {
		t.Error("a whole event refused")
	}
}

// A password in the URL never reaches an error (or the log it goes to).
func TestPluginMQTTClientURLRedacted(t *testing.T) {
	for _, u := range []string{"mqtt://u:hunter2@example.com", "mqtts://u:hunter2@example.com", "mqtts://u:hunter2@example.com:99999", "mqtts://u:hunter2@exa mple.com:%zz"} {
		_, _, err := mqttBrokerURL(u)
		if err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", u, err)
		}
	}
}

// onMessage gets the retain flag: a message the broker kept comes as retained, a live one not.
func TestPluginMQTTClientRetainFlag(t *testing.T) {
	port, roots, b := mqttTLSBrokerOf(t)
	if err := b.Publish("dev/state", []byte("kept"), true); err != nil {
		t.Fatal(err)
	}
	engine := wsEngine(t, "@t/ret", `{api = 2, limits = {internetHosts = {"example.com"}}}`)
	engine.PluginIO().mqttRoots = roots
	hm := engine.httpManager
	hm.isLocal = func(netip.Addr) bool { return false }
	hm.testResolve = map[string]string{"example.com": "127.0.0.1"}
	if _, e := runPlugin(t, engine, "@t/ret", `
		local p = Plugin:new("ret")
		p.events = ""
		local mq = assert(p:mqttClient("mqtts://example.com:`+port+`", {clientId = "r1"}))
		assert(mq:subscribe("dev/#", 0))
		mq:onConnect(function() assert(mq:publish("dev/cmd", "live")) end)
		mq:onMessage(function(topic, payload, retain)
			p.events = p.events .. payload .. "=" .. tostring(retain) .. ","
			if payload == "live" then mq:close() end
		end)
	`); e != "nil" {
		t.Fatal(e)
	}
	waitPlugin(t, engine, `Plugin._lookup("@t/ret").events`, "kept=true,live=false,")
	waitHandles(t, engine.PluginIO(), 0)
}
