package lua

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	lua "github.com/yuin/gopher-lua"

	"github.com/Domktorymysli/vclu/pkg/plugins"
)

const (
	mqttConnectTimeout    = 10 * time.Second
	mqttConnectTimeoutMax = 30 * time.Second
	mqttPacketMax         = 1 << 20 // one packet from the broker
	mqttPayloadMax        = 1 << 20 // one message the plugin publishes
	mqttMaxSubscriptions  = 64
	mqttFieldMax          = 1024 // client id, user, password, topic
	mqttWriteTimeout      = 2 * time.Second
	mqttPendingMax        = 32      // publishes queued or not yet acknowledged
	mqttPendingBytes      = 1 << 20 // their payloads
)

// mqttRemote: a plugin's client of a broker on the internet (#341), over TLS only; it does not
// reconnect by itself, the plugin opens a new one, as with a WebSocket.
type mqttRemote struct {
	host   string
	policy func() dialPolicy
	client mqtt.Client
	mu     sync.Mutex
	subs   map[string]byte // topic filter -> QoS, sent again on connect
	remote netip.Addr
	open   bool
	ended  bool
	// sends queue here and a writer hands them to paho, which may wait on a slow broker
	out          []mqttOut
	wake         chan struct{}
	pending      int // publishes queued or in flight (QoS 1: until the broker acknowledges)
	pendingBytes int
}

type mqttOut struct {
	sub, unsub bool
	topic      string
	payload    []byte
	qos        byte
	retain     bool
}

// queue adds a send for the writer. Caller holds m.mu.
func (m *mqttRemote) queue(o mqttOut) {
	m.out = append(m.out, o)
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// write sends what the plugin queued; a publish counts as pending until its token is done.
func (m *mqttRemote) write(h *ioHandle) {
	for {
		select {
		case <-h.done:
			return
		case <-m.wake:
		}
		m.mu.Lock()
		out := m.out
		m.out = nil
		m.mu.Unlock()
		for _, o := range out {
			switch {
			case o.sub:
				m.client.Subscribe(o.topic, o.qos, nil)
			case o.unsub:
				m.client.Unsubscribe(o.topic)
			default:
				t := m.client.Publish(o.topic, o.qos, o.retain, o.payload)
				go func(n int) {
					select {
					case <-t.Done():
					case <-h.done:
					}
					m.mu.Lock()
					m.pending--
					m.pendingBytes -= n
					m.mu.Unlock()
				}(len(o.payload))
			}
		}
	}
}

// end reports, once, how the connection ended.
func (m *mqttRemote) end(h *ioHandle, why string) { m.endOnce(h, why, false) }

// endWhole is end with the queue full: the close goes in all the same.
func (m *mqttRemote) endWhole(h *ioHandle, why string) { m.endOnce(h, why, true) }

func (m *mqttRemote) endOnce(h *ioHandle, why string, whole bool) {
	m.mu.Lock()
	first := !m.ended
	m.ended, m.open = true, false
	m.mu.Unlock()
	if first && !h.closed() {
		h.q.push2(ioEvent{err: why}, false, whole)
	}
}

func (m *mqttRemote) close() {
	go m.client.Disconnect(250)
}

// still: the broker is still on the plugin's internet list, at an address it may reach.
func (m *mqttRemote) still() error {
	p := internetOnly(m.policy())
	if err := p.checkURL(&url.URL{Host: m.host}); err != nil {
		return err
	}
	m.mu.Lock()
	ip := m.remote
	m.mu.Unlock()
	if ip.IsValid() {
		return p.allows(m.host, ip)
	}
	return nil
}

// internetOnly: the plugin's policy without the local network, whatever its lan says.
func internetOnly(p dialPolicy) dialPolicy {
	p.noLAN, p.lanPort = true, nil
	return p
}

// mqttLimitConn ends the connection on a packet over mqttPacketMax: the client would
// allocate what the broker's header announces (up to 256 MB) before reading it.
type mqttLimitConn struct {
	net.Conn
	state, shift, length, left int // state 0: type byte, 1: length bytes, 2: body
}

var errMQTTPacketTooBig = fmt.Errorf("a packet over %d bytes", mqttPacketMax)

func (c *mqttLimitConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	for i := 0; i < n; {
		switch c.state {
		case 0:
			c.state, c.shift, c.length = 1, 0, 0
			i++
		case 1:
			x := b[i]
			i++
			c.length |= int(x&0x7f) << c.shift
			c.shift += 7
			switch {
			case c.length > mqttPacketMax:
				return 0, errMQTTPacketTooBig
			case x&0x80 != 0 && c.shift >= 28:
				return 0, errors.New("a malformed packet length")
			case x&0x80 != 0:
			case c.length == 0:
				c.state = 0
			default:
				c.state, c.left = 2, c.length
			}
		case 2:
			k := min(c.left, n-i)
			i += k
			c.left -= k
			if c.left == 0 {
				c.state = 0
			}
		}
	}
	return n, err
}

// mqttBrokerURL reads mqtts://host:port (ssl:// and tls:// too, as brokers give them); plain
// MQTT is refused, a password would cross the internet in the clear.
func mqttBrokerURL(rawURL string) (host string, port int, err error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", 0, fmt.Errorf("not an mqtts://host:port URL")
	}
	rawURL = u.Redacted() // a password in it stays out of errors and logs
	switch u.Scheme {
	case "mqtts", "ssl", "tls":
	case "mqtt", "tcp", "ws", "wss":
		return "", 0, fmt.Errorf("%q: only MQTT over TLS (mqtts://), the password would go in the clear", rawURL)
	default:
		return "", 0, fmt.Errorf("%q is not an mqtts://host:port URL", rawURL)
	}
	if u.Hostname() == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" {
		return "", 0, fmt.Errorf("%q is not an mqtts://host:port URL", rawURL)
	}
	port = 8883
	if s := u.Port(); s != "" {
		if port, err = strconv.Atoi(s); err != nil || port < 1 || port > 65535 {
			return "", 0, fmt.Errorf("%q: port out of range", rawURL)
		}
	}
	return u.Hostname(), port, nil
}

type mqttOptions struct {
	clientID, username, password string
	keepAlive, timeout           time.Duration
}

// OpenMQTT connects the plugin to a broker on its internet host list, never on the local
// network or this machine; it connects, or fails, through the queue.
func (p *PluginIO) OpenMQTT(plugin, rawURL string, o mqttOptions, policy func() dialPolicy) (int, error) {
	host, port, err := mqttBrokerURL(rawURL)
	if err != nil {
		return 0, err
	}
	for name, v := range map[string]string{"clientId": o.clientID, "username": o.username, "password": o.password} {
		if len(v) > mqttFieldMax {
			return 0, fmt.Errorf("%s: at most %d bytes", name, mqttFieldMax)
		}
	}
	if o.timeout <= 0 {
		o.timeout = mqttConnectTimeout
	}
	if o.timeout > mqttConnectTimeoutMax {
		return 0, fmt.Errorf("timeout %s: at most %s", o.timeout, mqttConnectTimeoutMax)
	}
	if o.keepAlive <= 0 {
		o.keepAlive = 60 * time.Second
	}
	if o.keepAlive < 10*time.Second || o.keepAlive > 20*time.Minute {
		return 0, fmt.Errorf("keepAlive %s: 10 s to 20 min", o.keepAlive)
	}
	pol := internetOnly(policy())
	if ip, err := netip.ParseAddr(host); err == nil && (pol.isLocal(ip.WithZone("").Unmap()) || p.own(ip.WithZone("").Unmap())) {
		return 0, fmt.Errorf("refused %s: a broker on the internet only, not on the local network", ip)
	}
	if err := pol.checkURL(&url.URL{Host: host}); err != nil {
		return 0, err
	}
	m := &mqttRemote{host: host, subs: map[string]byte{}, wake: make(chan struct{}, 1)}
	m.policy = func() dialPolicy {
		q := internetOnly(policy())
		q.own = p.own
		return q
	}
	h, err := p.add(plugin, "mqtt", func(pluginIOGrant) error { return nil })
	if err != nil {
		return 0, err
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	opts := mqtt.NewClientOptions().
		AddBroker("tls://" + addr).
		SetClientID(o.clientID).
		SetUsername(o.username).
		SetPassword(o.password).
		SetKeepAlive(o.keepAlive).
		SetConnectTimeout(o.timeout).
		SetCleanSession(true).
		SetAutoReconnect(false).
		SetConnectRetry(false).
		SetWriteTimeout(mqttWriteTimeout)
	opts.SetCustomOpenConnectionFn(func(*url.URL, mqtt.ClientOptions) (net.Conn, error) {
		q := m.policy()
		if err := q.checkURL(&url.URL{Host: host}); err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), o.timeout)
		defer cancel()
		raw, err := q.dialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, err
		}
		if a, ok := raw.RemoteAddr().(*net.TCPAddr); ok {
			m.mu.Lock()
			m.remote = a.AddrPort().Addr().Unmap()
			m.mu.Unlock()
		}
		conn := tls.Client(raw, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, RootCAs: p.mqttRoots})
		if err := conn.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return nil, err
		}
		return &mqttLimitConn{Conn: conn}, nil
	})
	opts.SetOnConnectHandler(func(c mqtt.Client) {
		if h.closed() { // closed while connecting: Disconnect found nothing to end then
			go c.Disconnect(0)
			return
		}
		m.mu.Lock()
		m.open = true
		subs := make(map[string]byte, len(m.subs))
		for t, qos := range m.subs {
			subs[t] = qos
		}
		m.mu.Unlock()
		if len(subs) > 0 {
			c.SubscribeMultiple(subs, nil)
		}
		h.q.push(ioEvent{what: "connect"}, false)
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		if !h.closed() {
			log.Printf("[PLUGINS] %s: MQTT %s: %v", plugin, addr, err)
		}
		m.end(h, "connection lost: "+err.Error())
	})
	opts.SetDefaultPublishHandler(func(c mqtt.Client, msg mqtt.Message) {
		if !h.q.push(ioEvent{what: "message", data: msg.Payload(), ip: msg.Topic(), retain: msg.Retained()}, false) {
			// dropping would lose state changes silently: the plugin gets a close and reconnects
			m.endWhole(h, fmt.Sprintf("messages over %d bytes wait for the plugin", pluginIOQueueBytes))
			go c.Disconnect(0)
		}
	})
	m.client = mqtt.NewClient(opts)
	p.mu.Lock()
	h.mq = m
	p.mu.Unlock()
	go p.pump(h)
	go m.write(h)
	go func() {
		t := m.client.Connect()
		if !t.WaitTimeout(o.timeout + 5*time.Second) {
			m.end(h, "connect: no answer from the broker")
			m.client.Disconnect(0)
			return
		}
		if err := t.Error(); err != nil {
			m.end(h, "connect: "+err.Error())
		} else if h.closed() {
			m.client.Disconnect(0)
		}
	}()
	return h.id, nil
}

func (p *PluginIO) mqttHandle(id int, plugin string) (*mqttRemote, error) {
	h, err := p.handle(id, plugin)
	if err != nil || h.mq == nil {
		return nil, fmt.Errorf("connection closed")
	}
	return h.mq, nil
}

// SubscribeMQTT adds (or drops) a topic filter; one added before the connection goes on
// connect, as all do again after it.
func (p *PluginIO) SubscribeMQTT(id int, plugin, topic string, qos int, on bool) error {
	m, err := p.mqttHandle(id, plugin)
	if err != nil {
		return err
	}
	if !plugins.ValidTopicFilter(topic) || len(topic) > mqttFieldMax {
		return fmt.Errorf("%q is not a topic filter (+ for a whole level, # only at the end)", topic)
	}
	if qos < 0 || qos > 1 {
		return fmt.Errorf("qos %d: 0 or 1", qos)
	}
	m.mu.Lock()
	_, had := m.subs[topic]
	if on && !had && len(m.subs) >= mqttMaxSubscriptions {
		m.mu.Unlock()
		return fmt.Errorf("at most %d subscriptions on one connection", mqttMaxSubscriptions)
	}
	if on {
		m.subs[topic] = byte(qos)
	} else {
		delete(m.subs, topic)
	}
	if m.open && (on || had) {
		m.queue(mqttOut{sub: on, unsub: !on, topic: topic, qos: byte(qos)})
	}
	m.mu.Unlock()
	return nil
}

// PublishMQTT sends a message once connected; a topic is a name, not a filter.
func (p *PluginIO) PublishMQTT(id int, plugin, topic string, payload []byte, qos int, retain bool) error {
	m, err := p.mqttHandle(id, plugin)
	if err != nil {
		return err
	}
	if topic == "" || len(topic) > mqttFieldMax || strings.ContainsAny(topic, "+#") {
		return fmt.Errorf("%q is not a topic to publish on", topic)
	}
	if qos < 0 || qos > 1 {
		return fmt.Errorf("qos %d: 0 or 1", qos)
	}
	if len(payload) > mqttPayloadMax {
		return fmt.Errorf("a message over %d bytes", mqttPayloadMax)
	}
	if err := m.still(); err != nil {
		h, _ := p.handle(id, plugin)
		if h != nil {
			p.close(h)
		}
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case !m.open:
		return fmt.Errorf("not connected: publish after onConnect")
	case m.pending >= mqttPendingMax || m.pendingBytes+len(payload) > mqttPendingBytes:
		return fmt.Errorf("refused: %d messages (%d bytes) not sent or acknowledged yet, the broker does not take them", m.pending, m.pendingBytes)
	}
	m.pending++
	m.pendingBytes += len(payload)
	m.queue(mqttOut{topic: topic, payload: bytes.Clone(payload), qos: byte(qos), retain: retain})
	return nil
}

// recheckMQTT closes the plugin's connections its internet list no longer allows.
func (p *PluginIO) recheckMQTT(plugin string) {
	p.mu.Lock()
	var hs []*ioHandle
	for _, h := range p.handles {
		if h.plugin == plugin && h.mq != nil {
			hs = append(hs, h)
		}
	}
	p.mu.Unlock()
	for _, h := range hs {
		if err := h.mq.still(); err != nil {
			log.Printf("[PLUGINS] %s: MQTT %s closed: %v", plugin, h.mq.host, err)
			p.close(h)
		}
	}
}

func registerPluginMQTTFunctions(L *lua.LState, p *PluginIO, hm *HTTPManager) {
	// __go_pluginio_mqtt_open(pluginId, url, clientId, username, password, keepAliveSeconds,
	//   timeoutSeconds) -> id | nil, err
	L.SetGlobal("__go_pluginio_mqtt_open", L.NewFunction(func(L *lua.LState) int {
		plugin := L.CheckString(1)
		seconds := func(n int) time.Duration { return time.Duration(float64(L.OptNumber(n, 0)) * float64(time.Second)) }
		id, err := p.OpenMQTT(plugin, L.CheckString(2), mqttOptions{
			clientID: L.OptString(3, ""), username: L.OptString(4, ""), password: L.OptString(5, ""),
			keepAlive: seconds(6), timeout: seconds(7),
		}, func() dialPolicy { return hm.policy(plugin) })
		return pushResult(L, lua.LNumber(id), err)
	}))

	// __go_pluginio_mqtt_sub(id, pluginId, topic, qos, on) -> true | nil, err
	L.SetGlobal("__go_pluginio_mqtt_sub", L.NewFunction(func(L *lua.LState) int {
		err := p.SubscribeMQTT(L.CheckInt(1), L.CheckString(2), L.CheckString(3), L.OptInt(4, 0), L.ToBool(5))
		return pushResult(L, lua.LTrue, err)
	}))

	// __go_pluginio_mqtt_pub(id, pluginId, topic, payload, qos, retain) -> true | nil, err
	L.SetGlobal("__go_pluginio_mqtt_pub", L.NewFunction(func(L *lua.LState) int {
		err := p.PublishMQTT(L.CheckInt(1), L.CheckString(2), L.CheckString(3), []byte(L.CheckString(4)), L.OptInt(5, 0), L.ToBool(6))
		return pushResult(L, lua.LTrue, err)
	}))
}
