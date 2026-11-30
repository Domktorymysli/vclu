package plugins

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/luastr"
)

// loginWatchEvery: how often vclu itself looks at a running sign-in, so a finished one is saved
// also when the wizard was closed before it ended
var loginWatchEvery = time.Second

// loginWatchFor: how long a sign-in is watched; the plugin's own time limit is 300 s
const loginWatchFor = 310 * time.Second

// loginResults: a sign-in that ended while only the watcher looked at it, kept for the panel's
// next poll (pluginID|req)
var (
	loginResultsMu sync.Mutex
	loginResults   = map[string]LoginState{}
	loginLocks     sync.Map // pluginID|req -> *sync.Mutex: the panel's poll and the watcher take turns
)

// loginLock: one sign-in's polls go in turn; other plugins' sign-ins do not wait for it
func loginLock(key string) *sync.Mutex {
	m, _ := loginLocks.LoadOrStore(key, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// LoginState is a sign-in as the panel sees it; the secrets never leave vclu.
type LoginState struct {
	State string `json:"state"` // pending, done, error, gone
	QR    string `json:"qr,omitempty"`
	Code  string `json:"code,omitempty"`
	URL   string `json:"url,omitempty"`
	Hint  string `json:"hint,omitempty"`
	Error string `json:"error,omitempty"`
}

// ErrLoginRunning: the plugin is signing in already.
var ErrLoginRunning = errors.New("a sign-in is already running")

// HasLogin: the running plugin signs in from the wizard (plugin:login).
func (l *Loader) HasLogin(pluginID string) bool {
	if !l.IsLoaded(pluginID) {
		return false
	}
	out, err := l.luaExecutor.Execute(fmt.Sprintf(`return PluginSandbox:hasLogin(%s)`, luastr.Quote(pluginID)))
	return err == nil && out == "true"
}

// LoginStart starts the plugin's sign-in and returns its id for LoginPoll and LoginCancel.
func (l *Loader) LoginStart(pluginID string) (string, error) {
	if !l.IsLoaded(pluginID) {
		return "", fmt.Errorf("the plugin is not running: save its settings first")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	req := hex.EncodeToString(b)
	out, err := l.executeAsPlugin(pluginID, fmt.Sprintf(`return PluginSandbox:loginStart(%s, %s)`, luastr.Quote(pluginID), luastr.Quote(req)))
	if err != nil {
		// the sign-in may have started before fn failed: nobody could end it
		_ = l.LoginCancel(pluginID, req)
		return "", fmt.Errorf("login: %w", err)
	}
	if out == ErrLoginRunning.Error() {
		return "", ErrLoginRunning
	}
	if out != "" {
		return "", errors.New(out)
	}
	go l.watchLogin(pluginID, req)
	return req, nil
}

// watchLogin polls the sign-in until it ends; the poll that sees it done saves the secrets.
func (l *Loader) watchLogin(pluginID, req string) {
	for end := time.Now().Add(loginWatchFor); time.Now().Before(end); {
		time.Sleep(loginWatchEvery)
		key := pluginID + "|" + req
		lock := loginLock(key)
		lock.Lock() // with the panel's poll: the result is either taken or kept, never lost
		st, err := l.pollLogin(pluginID, req)
		if err != nil || st.State == "pending" {
			lock.Unlock()
			continue
		}
		if st.State != "gone" { // gone: the panel's poll took the result already
			loginResultsMu.Lock()
			loginResults[key] = st
			loginResultsMu.Unlock()
			time.AfterFunc(10*time.Minute, func() {
				loginResultsMu.Lock()
				delete(loginResults, key)
				loginResultsMu.Unlock()
				loginLocks.Delete(key)
			})
		} else {
			loginLocks.Delete(key)
		}
		lock.Unlock()
		return
	}
}

// LoginPoll returns the sign-in's state; when it is done, its secrets are saved and given
// to the running plugin.
func (l *Loader) LoginPoll(pluginID, req string) (LoginState, error) {
	key := pluginID + "|" + req
	lock := loginLock(key)
	lock.Lock()
	defer lock.Unlock()
	loginResultsMu.Lock()
	st, ok := loginResults[key]
	delete(loginResults, key)
	loginResultsMu.Unlock()
	if ok {
		return st, nil
	}
	st, err := l.pollLogin(pluginID, req)
	if err == nil && st.State != "pending" {
		loginLocks.Delete(key) // ended: the watcher sees gone and stops
	}
	return st, err
}

func (l *Loader) pollLogin(pluginID, req string) (LoginState, error) {
	out, err := l.luaExecutor.Execute(fmt.Sprintf(`return PluginSandbox:loginPoll(%s, %s)`, luastr.Quote(pluginID), luastr.Quote(req)))
	if err != nil {
		return LoginState{}, err
	}
	var r struct {
		State   string            `json:"state"`
		Show    json.RawMessage   `json:"show"`
		Err     string            `json:"err"`
		Secrets map[string]string `json:"secrets"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		return LoginState{}, fmt.Errorf("login: %w", err)
	}
	st := LoginState{State: r.State, Error: r.Err}
	if len(r.Show) > 0 && string(r.Show) != "[]" {
		_ = json.Unmarshal(r.Show, &st)
		st.State, st.Error = r.State, r.Err
	}
	if r.State != "done" {
		return st, nil
	}
	if err := l.saveLoginSecrets(pluginID, r.Secrets); err != nil {
		return LoginState{State: "error", Error: "the sign-in worked, but saving it failed: " + err.Error()}, nil
	}
	return LoginState{State: "done"}, nil
}

func (l *Loader) saveLoginSecrets(pluginID string, secrets map[string]string) error {
	if err := SetPluginSecrets(l.serverDir, pluginID, secrets); err != nil {
		return err
	}
	all, err := PluginSecrets(l.serverDir, pluginID)
	if err != nil {
		return err
	}
	j, _ := json.Marshal(all)
	_, err = l.luaExecutor.Execute(fmt.Sprintf(`PluginSandbox:setSecrets(%s, JSON:decode(%s))`, luastr.Quote(pluginID), luastr.Quote(string(j))))
	return err
}

// LoginCancel ends the sign-in; the plugin's later show and done change nothing.
func (l *Loader) LoginCancel(pluginID, req string) error {
	_, err := l.luaExecutor.Execute(fmt.Sprintf(`PluginSandbox:loginCancel(%s, %s)`, luastr.Quote(pluginID), luastr.Quote(req)))
	return err
}
