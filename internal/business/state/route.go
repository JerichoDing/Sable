package state

import "slices"

// RouteHistory stores presentation snapshots, never sessions or I/O. Callers
// supply the current frame when moving Back/Forward; parent-only stacks can
// DiscardTop without retaining a forward pointer to a closed form.
type RouteHistory[T any] struct {
	back, forward []T
	epoch         uint64
}

func (h *RouteHistory[T]) Len() int         { return len(h.back) }
func (h *RouteHistory[T]) CanForward() bool { return len(h.forward) > 0 }
func (h *RouteHistory[T]) Epoch() uint64    { return h.epoch }

// Touch invalidates callbacks when switching sibling views at the same depth.
func (h *RouteHistory[T]) Touch()       { h.epoch++ }
func (h *RouteHistory[T]) Push(frame T) { h.back = append(h.back, frame); h.forward = nil; h.Touch() }
func (h *RouteHistory[T]) Clear()       { h.back, h.forward = nil, nil; h.Touch() }
func (h *RouteHistory[T]) Peek() (T, bool) {
	if len(h.back) == 0 {
		var zero T
		return zero, false
	}
	return h.back[len(h.back)-1], true
}
func takeLast[T any](stack *[]T) (T, bool) {
	s := *stack
	var zero T
	if len(s) == 0 {
		return zero, false
	}
	i := len(s) - 1
	v := s[i]
	s[i] = zero
	*stack = s[:i]
	return v, true
}
func (h *RouteHistory[T]) Back(current T) (T, bool) {
	v, ok := takeLast(&h.back)
	if ok {
		h.forward = append(h.forward, current)
		h.Touch()
	}
	return v, ok
}
func (h *RouteHistory[T]) Forward(current T) (T, bool) {
	v, ok := takeLast(&h.forward)
	if ok {
		h.back = append(h.back, current)
		h.Touch()
	}
	return v, ok
}
func (h *RouteHistory[T]) DiscardTop() (T, bool) {
	v, ok := takeLast(&h.back)
	if ok {
		h.forward = nil
		h.Touch()
	}
	return v, ok
}

// Parents returns an independent stack for a round trip through another route.
func (h *RouteHistory[T]) Parents() []T { return slices.Clone(h.back) }
func (h *RouteHistory[T]) Restore(frames []T) {
	h.back, h.forward = slices.Clone(frames), nil
	h.Touch()
}
