// Package state contains UI-independent state owned by a single host (normally
// the UI thread). Workers carry tickets, not pointers to mutable view data.
package state

import "errors"

// AsyncTicket identifies one operation on one owner, even across A → B → A.
// Copy the ticket to a worker and deliver it back on the owning thread.
type AsyncTicket struct {
	Scope string
	Epoch uint64
	id    *uint64
}

// MutationGuard rejects a second submission until the first settles. Do not
// copy an active guard. A change of scope immediately invalidates old tickets.
type MutationGuard struct {
	scope  string
	epoch  uint64
	active *uint64
}

func (g *MutationGuard) Busy() bool  { return g.active != nil }
func (g *MutationGuard) Invalidate() { g.epoch++; g.active = nil }
func (g *MutationGuard) EnsureScope(scope string) bool {
	if g.scope == scope {
		return false
	}
	g.Invalidate()
	g.scope = scope
	return true
}
func (g *MutationGuard) Start(scope string) (AsyncTicket, bool) {
	g.EnsureScope(scope)
	if g.Busy() {
		return AsyncTicket{}, false
	}
	g.epoch++
	// A fresh identity also fences a host that replaces an entire form with
	// its zero value at the same address, where a local counter could repeat.
	id := g.epoch
	g.active = &id
	return AsyncTicket{Scope: scope, Epoch: id, id: g.active}, true
}
func (g *MutationGuard) IsCurrent(t AsyncTicket) bool {
	return g.active != nil && t.id == g.active && t.Epoch == g.epoch && t.Scope == g.scope
}
func (g *MutationGuard) Finish(t AsyncTicket) bool {
	if !g.IsCurrent(t) {
		return false
	}
	g.active = nil
	return true
}

type AsyncSnapshot[T any] struct {
	Scope        string
	Epoch        uint64
	Busy, Loaded bool
	Err          string
	Data         T
}

// AsyncResource retains the last successful value when a same-scope refresh
// fails. Switching scopes must never display the previous owner's data.
type AsyncResource[T any] struct {
	guard  MutationGuard
	data   T
	loaded bool
	err    string
}

func (r *AsyncResource[T]) resetData()  { var zero T; r.data, r.loaded, r.err = zero, false, "" }
func (r *AsyncResource[T]) Invalidate() { r.guard.Invalidate(); r.resetData() }
func (r *AsyncResource[T]) EnsureScope(scope string) bool {
	if !r.guard.EnsureScope(scope) {
		return false
	}
	r.resetData()
	return true
}
func (r *AsyncResource[T]) StartLoad(scope string) (AsyncTicket, bool) {
	r.EnsureScope(scope)
	t, ok := r.guard.Start(scope)
	if ok {
		r.err = ""
	}
	return t, ok
}
func (r *AsyncResource[T]) FinishSuccess(t AsyncTicket, data T) bool {
	if !r.guard.Finish(t) {
		return false
	}
	r.data, r.loaded, r.err = data, true, ""
	return true
}
func (r *AsyncResource[T]) FinishError(t AsyncTicket, errText string) bool {
	if !r.guard.Finish(t) {
		return false
	}
	r.err = errText
	return true
}

// Current is a value snapshot. Treat maps and slices within Data as read-only.
func (r *AsyncResource[T]) Current() AsyncSnapshot[T] {
	return AsyncSnapshot[T]{Scope: r.guard.scope, Epoch: r.guard.epoch, Busy: r.guard.Busy(), Loaded: r.loaded, Err: r.err, Data: r.data}
}

var ErrBusy = errors.New("已有操作正在进行")

// DraftForm keeps the last confirmed value distinct from text being edited.
// A success confirms exactly what was submitted, never newer unsaved input.
type DraftForm[T comparable] struct {
	Value               T
	original, submitted T
	guard               MutationGuard
}

func (f *DraftForm[T]) Open(value T) {
	f.guard.Invalidate()
	f.Value, f.original = value, value
	var zero T
	f.submitted = zero
}
func (f *DraftForm[T]) Dirty() bool { return f.Value != f.original }
func (f *DraftForm[T]) Busy() bool  { return f.guard.Busy() }
func (f *DraftForm[T]) Start(scope string, validate func(T) error) (AsyncTicket, error) {
	if f.guard.Busy() {
		return AsyncTicket{}, ErrBusy
	}
	if validate != nil {
		if err := validate(f.Value); err != nil {
			return AsyncTicket{}, err
		}
	}
	ticket, _ := f.guard.Start(scope)
	f.submitted = f.Value
	return ticket, nil
}
func (f *DraftForm[T]) Finish(t AsyncTicket, err error) bool {
	if !f.guard.Finish(t) {
		return false
	}
	if err == nil {
		f.original = f.submitted
	}
	var zero T
	f.submitted = zero
	return true
}
func (f *DraftForm[T]) Discard() { f.Open(f.original) }
