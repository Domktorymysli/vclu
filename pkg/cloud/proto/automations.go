package proto

// Automations (protocol section 7b): sandboxed Lua that vCLU checks,
// simulates, keeps and runs. vCLU is their only store; the cloud reaches them through the
// tunnel on PathAutomations as the person (HeaderActor), only when vCLU offers CapAutomations.
// A member sees their own automations and another's whose devices they all may see in the app,
// with its runs and its code; only its author changes it.

const (
	CapAutomations = "automations"
	// CapAutomationPhrases: vCLU serves PathAutomationPhrase; only together with CapAutomations.
	CapAutomationPhrases = "automation_phrases"

	// PathAutomations: GET lists (AutomationList), POST puts (AutomationPut →
	// AutomationPutResult); PathAutomations+"/<id>": GET (Automation with Code and Runs),
	// PATCH (AutomationPatch), DELETE (to vCLU's trash); "/<id>/versions": GET
	// ([]AutomationVersion without Code, newest first); "/<id>/versions/<n>": GET (with Code).
	// Errors are AutomationError.
	PathAutomations = "/_cloud/automations"

	// PathAutomationPhrase: POST AutomationPhrase → AutomationPhraseResult, 200 also when nothing
	// matches. Apart from PathAutomations, where "phrase" is a valid id.
	PathAutomationPhrase = "/_cloud/automation-phrase"
)

// Kinds of automation.
const (
	AutomationStanding = "standing" // runs until turned off or deleted
	AutomationOnce     = "once"     // ends after one run of its triggers, or at EndsAt
)

// Statuses of an automation, as vCLU reports them.
const (
	AutomationStatusOn       = "on"
	AutomationStatusOff      = "off"       // turned off by its author, or a save that failed the checks
	AutomationStatusError    = "error"     // failed to load, or failed three runs in a row: it does not run
	AutomationStatusPaused   = "paused"    // all automations paused in vCLU, or a safety limit
	AutomationStatusDone     = "done"      // a one-off that ended; moves to the trash a day later
	AutomationStatusMissed   = "missed"    // a one-off whose time passed while vCLU was down: never run late
	AutomationStatusNoAccess = "no_access" // a device became unreachable, or its author left the home
	AutomationStatusChanged  = "changed"   // its file was edited outside vCLU: off until enabled again
)

// AutomationList is the answer to GET PathAutomations.
type AutomationList struct {
	// Paused is set while vCLU's switch "pause all automations" is on (like turning the cloud
	// off for a while): none of them runs, and everyone sees who did it and when.
	Paused      *AutomationsPaused `json:"paused,omitempty"`
	Automations []Automation       `json:"automations"`
	// Hidden counts the others' automations left out: on a device this member does not see.
	Hidden int `json:"hidden,omitempty"`
	// AppOff: the owner does not let members write automations from the app. The list stays;
	// creating, changing and turning on answer AutomationErrNotAllowed.
	AppOff bool `json:"app_off,omitempty"`
}

// AutomationsPaused says who paused all automations in vCLU, and since when.
type AutomationsPaused struct {
	By     string `json:"by"`               // "user:<name>", "cloud:<id>", or "vclu" for a safety limit
	At     int64  `json:"at"`               // unix seconds
	Reason string `json:"reason,omitempty"` // for a safety limit
}

// Automation is one automation. Code and Runs are filled only for GET PathAutomations/<id>.
type Automation struct {
	ID          string             `json:"id"`
	Text        string             `json:"text"`   // a short description
	Author      string             `json:"author"` // "cloud:<id>", "agent:<bot>", "user:<name>"
	Kind        string             `json:"kind"`   // AutomationStanding or AutomationOnce
	EndsAt      int64              `json:"ends_at,omitempty"`
	Enabled     bool               `json:"enabled"`
	Status      string             `json:"status"`
	Reason      string             `json:"reason,omitempty"` // why it is off, in error, paused...
	NotifyOnRun bool               `json:"notify_on_run"`    // push to the author after each run that did something
	Devices     []AutomationDevice `json:"devices"`
	Triggers    []string           `json:"triggers,omitempty"` // "change of Lodówka", "at 23:00", "every 5m"
	Phrases     []string           `json:"phrases,omitempty"`  // as the author wrote them
	Next        int64              `json:"next,omitempty"`     // its next timer, unix seconds
	LastRun     *AutomationRun     `json:"last_run,omitempty"`
	Created     int64              `json:"created"`
	Updated     int64              `json:"updated"`
	UpdatedBy   string             `json:"updated_by,omitempty"`
	Version     int                `json:"version"`        // the current version's number
	Note        string             `json:"note,omitempty"` // the current version's note
	Code        string             `json:"code,omitempty"`
	Runs        []AutomationRun    `json:"runs,omitempty"` // newest last, at most 20
}

// AutomationDevice is a device an automation uses.
type AutomationDevice struct {
	Path string `json:"path"` // the snapshot's path
	Name string `json:"name"`
}

// AutomationRun is one run, real or simulated.
type AutomationRun struct {
	At      int64              `json:"at"`
	Cause   string             `json:"cause"` // "Lodówka: 1", "at 23:00"
	Effects []AutomationEffect `json:"effects,omitempty"`
	Error   string             `json:"error,omitempty"`
}

// AutomationEffect is what one action of a run did.
type AutomationEffect struct {
	Kind   string `json:"kind"` // set, execute, notify
	Path   string `json:"path,omitempty"`
	Name   string `json:"name,omitempty"`
	Value  any    `json:"value,omitempty"`
	Method string `json:"method,omitempty"`
	Text   string `json:"text,omitempty"`
	Result string `json:"result"` // ok, unchanged, refused: <why>, failed: <why>; "simulated" in a simulation
}

// AutomationPut creates an automation as the actor, or replaces one of theirs (same ID).
// vCLU checks the code, then simulates it; DryRun stops there. Without DryRun it is saved,
// and enabled only when the simulation found no error.
type AutomationPut struct {
	ID          string `json:"id,omitempty"` // empty: vCLU picks one from Text
	Code        string `json:"code"`
	Text        string `json:"text"`
	Kind        string `json:"kind"`
	EndsAt      int64  `json:"ends_at,omitempty"` // AutomationOnce: when it gives up; 0 = the end of the next day
	NotifyOnRun bool   `json:"notify_on_run"`
	DryRun      bool   `json:"dry_run,omitempty"`
	// Note is kept with the version this put makes.
	Note string `json:"note,omitempty"`
	// RestoredFrom: the code is that version's, brought back.
	RestoredFrom int `json:"restored_from,omitempty"`
}

// AutomationVersion is one kept state of an automation's code: vCLU keeps the last 10, with
// each one's note, and drops them with the automation from its trash.
type AutomationVersion struct {
	Version int    `json:"version"`
	At      int64  `json:"at"`
	By      string `json:"by"`             // as Automation.Author
	Note    string `json:"note,omitempty"` // empty: changed by hand in vCLU
	Text    string `json:"text,omitempty"`
	Kind    string `json:"kind"`
	EndsAt  int64  `json:"ends_at,omitempty"`
	Code    string `json:"code,omitempty"` // only for one version
	// RestoredFrom is the version it was brought back from, 0 for new code.
	RestoredFrom int `json:"restored_from,omitempty"`
}

// AutomationPutResult is vCLU's answer to AutomationPut. Accepted is false when the code or
// the simulation failed: Error says why the code was refused.
type AutomationPutResult struct {
	ID         string               `json:"id"`
	Accepted   bool                 `json:"accepted"`
	Error      string               `json:"error,omitempty"`
	Simulation AutomationSimulation `json:"simulation"`
	Automation *Automation          `json:"automation,omitempty"` // as saved; nil with DryRun
}

// AutomationSimulation is what the automation would do on a virtual clock, nothing carried out.
type AutomationSimulation struct {
	From      int64                `json:"from"`
	To        int64                `json:"to"`
	Runs      []AutomationRun      `json:"runs"`
	Waits     []string             `json:"waits,omitempty"`     // device changes it waits for that were not simulated
	Conflicts []AutomationConflict `json:"conflicts,omitempty"` // other automations that change the same device the other way
}

// AutomationConflict is another automation fighting over a device.
type AutomationConflict struct {
	ID     string `json:"id"`
	Author string `json:"author"`
	Path   string `json:"path"`
	At     int64  `json:"at"`
}

// AutomationPatch changes what the author may change without new code; nil fields stay.
type AutomationPatch struct {
	Enabled     *bool `json:"enabled,omitempty"`
	NotifyOnRun *bool `json:"notify_on_run,omitempty"`
}

// AutomationPhrase asks vCLU to run the automation waiting for Text, as the person. The whole
// text has to match, but for letter case, punctuation and spaces.
type AutomationPhrase struct {
	Text string `json:"text"`
}

// AutomationPhraseResult is the answer. Matched is false also when the person may not use every
// device of the automation: it does not tell that the phrase exists.
type AutomationPhraseResult struct {
	Matched bool           `json:"matched"`
	Reason  string         `json:"reason,omitempty"` // "paused": matched, nothing ran
	ID      string         `json:"id,omitempty"`
	Name    string         `json:"name,omitempty"` // the automation's Text
	Run     *AutomationRun `json:"run,omitempty"`  // effects and error
}

// AutomationError is vCLU's error answer on PathAutomations and PathAutomationPhrase, with the HTTP status.
type AutomationError struct {
	Error   string `json:"error"`   // one of the codes below
	Message string `json:"message"` // for the log, English
}

// Error codes of AutomationError.
const (
	AutomationErrInvalid   = "invalid"   // 400: bad JSON, id, kind
	AutomationErrForbidden = "forbidden" // 403: not the author
	// 403: the owner does not let members write automations from the app (AutomationList.AppOff)
	AutomationErrNotAllowed = "not_allowed"
	AutomationErrNotFound   = "not_found" // 404
	AutomationErrLimit      = "limit"     // 409: 50 automations in the home, or 10 standing of this person
	AutomationErrBlocked    = "blocked"   // 422: the code names a device automations may never touch
	AutomationErrOff        = "off"       // 503: automations are switched off in vCLU's configuration
	// 409 on put (also with DryRun) and on enabling: an enabled automation has the phrase
	AutomationErrPhraseTaken = "phrase_taken"
	AutomationErrBusy        = "busy" // 503: vCLU did not answer in time: try again in a moment
)
