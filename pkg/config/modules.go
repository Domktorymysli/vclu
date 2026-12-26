package config

import (
	"crypto/rand"
	"fmt"
	"log"
	"regexp"
	"strconv"
)

type ModuleCategory string

const (
	ModuleCategoryOutput ModuleCategory = "output"
	ModuleCategoryInput  ModuleCategory = "input"
	ModuleCategoryAnalog ModuleCategory = "analog"
)

type IOType struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	LuaType     int    `json:"luaType"`
	Prefix      string `json:"prefix"`
	Description string `json:"description"`
	Count       int    `json:"count"`
}

type ModuleType struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Category     ModuleCategory `json:"category"`
	Description  string         `json:"description"`
	HardwareType uint8          `json:"hardwareType"`
	SerialPrefix uint32         `json:"serialPrefix"`
	IOTypes      []IOType       `json:"ioTypes"`
	Icon         string         `json:"icon"`
}

type ModuleInstance struct {
	ID           string `json:"id"`
	TypeID       string `json:"typeId"`
	Serial       string `json:"serial"`
	Name         string `json:"name"`
	HardwareType uint8  `json:"hardwareType"`
}

type IOInstance struct {
	ID       string `json:"id"`
	ModuleID string `json:"moduleId"`
	TypeID   string `json:"typeId"`
	Index    int    `json:"index"`
	Name     string `json:"name"`
	LuaType  int    `json:"luaType"`
}

var PredefinedModules = []ModuleType{
	{
		ID:           "dout8t",
		Name:         "DOUT8T",
		Category:     ModuleCategoryOutput,
		Description:  "8x Digital Output + 8x Digital Input + 1x Analog",
		HardwareType: 0x1e,
		SerialPrefix: 3300,
		IOTypes: []IOType{
			{ID: "dout", Name: "DOUT", LuaType: 4, Prefix: "DOU", Description: "Digital Output", Count: 8},
			{ID: "din", Name: "DIN", LuaType: 3, Prefix: "DIN", Description: "Digital Input", Count: 8},
			{ID: "analogin", Name: "AnalogIN", LuaType: 12, Prefix: "ANA", Description: "Analog Input", Count: 1},
		},
		Icon: "bi-toggle-on",
	},
	{
		ID:           "relay4",
		Name:         "RELAY4",
		Category:     ModuleCategoryOutput,
		Description:  "4x Relay Output + 1x Analog",
		HardwareType: 0x15,
		SerialPrefix: 2010,
		IOTypes: []IOType{
			{ID: "relay_dout", Name: "DOUT", LuaType: 4, Prefix: "DOU", Description: "Relay Output", Count: 4},
			{ID: "analogin", Name: "AnalogIN", LuaType: 12, Prefix: "ANA", Description: "Analog Input", Count: 1},
		},
		Icon: "bi-lightning",
	},
	{
		ID:           "din8",
		Name:         "DIN8",
		Category:     ModuleCategoryInput,
		Description:  "8x Digital Input + 1x Analog",
		HardwareType: 0x14,
		SerialPrefix: 1810,
		IOTypes: []IOType{
			{ID: "din", Name: "DIN", LuaType: 3, Prefix: "DIN", Description: "Digital Input", Count: 8},
			{ID: "analogin", Name: "AnalogIN", LuaType: 12, Prefix: "ANA", Description: "Analog Input", Count: 1},
		},
		Icon: "bi-hand-index",
	},
}

func GetModuleByID(id string) *ModuleType {
	for i := range PredefinedModules {
		if PredefinedModules[i].ID == id {
			return &PredefinedModules[i]
		}
	}
	return nil
}

func GenerateModuleSerial(moduleType *ModuleType) string {
	randomPart := generateRandom5Digits()
	prefix := moduleType.SerialPrefix / 100
	return fmt.Sprintf("%d%07d", prefix, randomPart)
}

func GenerateIOID(prefix string) string {
	randomPart := generateRandom4Digits()
	return fmt.Sprintf("%s%04d", prefix, randomPart)
}

func GenerateIOObjectsForModule(moduleInstance *ModuleInstance, moduleType *ModuleType) []IOInstance {
	var objects []IOInstance
	for _, ioType := range moduleType.IOTypes {
		for i := 0; i < ioType.Count; i++ {
			objects = append(objects, IOInstance{
				ID:       GenerateIOID(ioType.Prefix),
				ModuleID: moduleInstance.ID,
				TypeID:   ioType.ID,
				Index:    i,
				Name:     fmt.Sprintf("%s_%s%d", moduleInstance.Name, ioType.Prefix, i+1),
				LuaType:  ioType.LuaType,
			})
		}
	}
	return objects
}

func generateRandom5Digits() uint32 {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return (uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])) % 10000000
}

func generateRandom4Digits() uint16 {
	b := make([]byte, 2)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return (uint16(b[0])<<8 | uint16(b[1])) % 10000
}

// ProjectObject is an object of a module as an om.lua from the Object Manager names it.
type ProjectObject struct {
	ID     string // DOU5577
	Module string // mm_331761139
	Class  int    // Lua type: 4 DOUT, 3 DIN, 12 AnalogIN
	Index  int
}

// IORename is an object of a virtual module that took the project's id.
type IORename struct {
	Module ModuleInstance
	TypeID string
	Index  int
	Old    string
	New    string
}

// reProjectID is an object id vCLU takes from om.lua: a Lua name, as OM writes DOU5577.
var reProjectID = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,31}$`)

// TakeProjectIDs gives the objects of virtual modules the ids the project names them with,
// matched by module serial, Lua type and index. An object the project does not name, or
// names ambiguously, keeps its id, as does a module the project lacks.
func (d *VCLUDeviceConfig) TakeProjectIDs(objs []ProjectObject) []IORename {
	if d == nil || len(d.IOObjects) == 0 {
		return nil
	}
	type slot struct {
		module     string
		class, idx int
	}
	ids := map[slot]string{}
	bad := map[slot]bool{}
	uses := map[string]int{}
	for _, o := range objs {
		if reProjectID.MatchString(o.ID) {
			uses[o.ID]++
		}
	}
	for _, o := range objs {
		k := slot{o.Module, o.Class, o.Index}
		// an id twice in om.lua or a slot named twice: Lua keeps the last, vCLU keeps its own
		if !reProjectID.MatchString(o.ID) || uses[o.ID] > 1 || (ids[k] != "" && ids[k] != o.ID) {
			bad[k] = true
			continue
		}
		ids[k] = o.ID
	}
	serials := map[string]int{}
	for _, m := range d.Modules {
		serials[m.Serial]++
	}
	modules := map[string]ModuleInstance{}
	logged := map[string]bool{}
	for _, m := range d.Modules {
		// two modules with one serial: the project cannot tell them apart
		if serials[m.Serial] > 1 {
			if !logged[m.Serial] {
				log.Printf("[MODULES] modules share serial %s: their ids are not taken from the project", m.Serial)
				logged[m.Serial] = true
			}
			continue
		}
		if s := parseSerialToUint32(m.Serial); s != 0 && strconv.FormatUint(uint64(s), 10) == m.Serial {
			modules[m.ID] = m
		}
	}
	var out []IORename
	for i := range d.IOObjects {
		io := &d.IOObjects[i]
		m, ok := modules[io.ModuleID]
		if !ok {
			continue
		}
		k := slot{"mm_" + m.Serial, io.LuaType, io.Index}
		id := ids[k]
		if bad[k] || id == "" || id == io.ID {
			continue
		}
		out = append(out, IORename{Module: m, TypeID: io.TypeID, Index: io.Index, Old: io.ID, New: id})
		io.ID = id
	}
	return out
}
