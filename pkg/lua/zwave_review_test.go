package lua

import (
	"errors"
	"testing"
)

// pinCheckingZWave refuses a malformed S2 PIN at once, as pkg/zwave's answerDSK does.
type pinCheckingZWave struct{ *fakeZWave }

func (p pinCheckingZWave) Call(network, op string, args []byte, req string) error {
	if err := p.fakeZWave.Call(network, op, args, req); err != nil {
		return err
	}
	a := p.args[len(p.args)-1]
	if pin, _ := a["pin"].(string); op == "dsk" && pin != "" && len(pin) != 5 {
		return errors.New("zwave: the PIN must be the first five digits of the DSK")
	}
	return nil
}

// A mistyped PIN is refused by Go before it reaches the inclusion; the user (or a plugin UI)
// must be able to answer the same request again instead of waiting 240 s for the timeout.
func TestReviewZWaveDskRetryAfterRefusedPIN(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(func() { engine.Close() })
	fz := &fakeZWave{}
	engine.SetZWave(pinCheckingZWave{fz})
	runLua(t, engine, `zw = ZWave.new("dom"); zw:onDsk(function(req) dskReq = req; req:pin("1234") end)`)
	fz.push(`{"net":"dom","type":"dsk","req":"dsk1","dsk":"?????-12345-11111-22222-33333-44444-55555-66666"}`)
	runLua(t, engine, `ZWave.pollEvents()`)
	runLua(t, engine, `dskReq:pin("12345")`)
	var pins []any
	for i, c := range fz.calls {
		if c == "dom dsk" {
			pins = append(pins, fz.args[i]["pin"])
		}
	}
	if len(pins) != 2 || pins[1] != "12345" {
		t.Fatalf("PIN answers sent: %v (the corrected PIN never reached Go)", pins)
	}
}
