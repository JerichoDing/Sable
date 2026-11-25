package teamcore

import "mygo-pilot/internal/business/state"

// DelegationResults belongs to one session binding. The host replaces it when
// that binding changes. Workers carry only a ticket, never this cache or its texts.
type DelegationResults struct {
	expanded string
	entries  map[string]*state.AsyncResource[string]
}

func (d *DelegationResults) IsExpanded(id string) bool { return id != "" && d.expanded == id }

// Toggle returns true when the row opens. Closing a row keeps its cached result.
func (d *DelegationResults) Toggle(id string) bool {
	if id == "" {
		return false
	}
	if d.IsExpanded(id) {
		d.expanded = ""
		return false
	}
	d.expanded = id
	return true
}

func (d *DelegationResults) Current(id string) state.AsyncSnapshot[string] {
	if r := d.entries[id]; r != nil {
		return r.Current()
	}
	return state.AsyncSnapshot[string]{}
}

// Start coalesces reads per ID and caches every success, including empty output.
// A failure is not a cache hit: reopening the row can retry.
func (d *DelegationResults) Start(id string) (state.AsyncTicket, bool) {
	if id == "" {
		return state.AsyncTicket{}, false
	}
	r := d.entries[id]
	if r == nil {
		if d.entries == nil {
			d.entries = make(map[string]*state.AsyncResource[string])
		}
		r = new(state.AsyncResource[string])
		d.entries[id] = r
	} else if r.Current().Loaded {
		return state.AsyncTicket{}, false
	}
	return r.StartLoad(id)
}

func (d *DelegationResults) Finish(t state.AsyncTicket, text string, err error) bool {
	r := d.entries[t.Scope]
	if r == nil {
		return false
	}
	if err != nil {
		return r.FinishError(t, err.Error())
	}
	return r.FinishSuccess(t, text)
}

func (d *DelegationResults) Text(id string) string {
	s := d.Current(id)
	switch {
	case s.Err != "":
		return "加载失败：" + s.Err + "（收起后重试）"
	case !s.Loaded:
		return "（加载中…）"
	case s.Data == "":
		return "（无输出）"
	default:
		return s.Data
	}
}
