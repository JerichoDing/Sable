package cdp

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"mygo-pilot/internal/protocol"

	cdproto "github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/dom"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// Operation is the low-level CDP input. The host must separately enforce session
// ownership, file boundaries and approval before invoking script or upload.
type Operation = protocol.BrowserOperation
type Metadata = protocol.BrowserTab
type Element = protocol.BrowserElement
type Observation = protocol.BrowserObservation
type Result struct {
	Tab         Metadata     `json:"tab"`
	Observation *Observation `json:"observation,omitempty"`
	Text        string       `json:"text,omitempty"`
	Value       any          `json:"value,omitempty"`
	PNG         []byte       `json:"-"`
}

//go:embed world.js
var worldSource string

// CachedMetadata never calls Chrome; safe to read from the UI render path.
func (t *Tab) CachedMetadata() Metadata {
	t.metaMu.Lock()
	m := t.meta
	t.metaMu.Unlock()
	m.Generation, m.Closed = t.generation.Load(), t.closed.Load() || t.ctx.Err() != nil || (t.b != nil && t.b.Closed())
	return m
}

func (t *Tab) onEvent(ev any) {
	// CDP listeners run synchronously on the socket reader. Never acquire op or
	// send CDP commands here; navigation must invalidate references immediately.
	t.metaMu.Lock()
	defer t.metaMu.Unlock()
	switch e := ev.(type) {
	case *page.EventFrameNavigated:
		if e.Frame != nil && ((t.documentFrame == "" && e.Frame.ParentID == "") || e.Frame.ID == t.documentFrame) {
			t.generation.Add(1)
			t.meta.URL = e.Frame.URL
			t.requestMetadata()
		}
	case *page.EventLoadEventFired, *page.EventDomContentEventFired:
		t.requestMetadata()
	case *page.EventDocumentOpened:
		if e.Frame != nil && ((t.documentFrame == "" && e.Frame.ParentID == "") || e.Frame.ID == t.documentFrame) {
			t.generation.Add(1)
		}
	case *page.EventNavigatedWithinDocument:
		// Conservative: history/hash navigation also requires fresh references.
		t.generation.Add(1)
	case *runtime.EventExecutionContextCreated:
		if e.Context != nil {
			t.contexts[e.Context.ID] = e.Context.UniqueID
		}
	case *runtime.EventExecutionContextsCleared:
		clear(t.contexts)
	case *runtime.EventExecutionContextDestroyed:
		for id, unique := range t.contexts {
			if unique == e.ExecutionContextUniqueID {
				delete(t.contexts, id)
			}
		}
	}
}

func (t *Tab) operationContext(parent context.Context) (context.Context, func(), error) {
	return t.operationContextTimeout(parent, 30*time.Second)
}
func (t *Tab) operationContextTimeout(parent context.Context, timeout time.Duration) (context.Context, func(), error) {
	if err := parent.Err(); err != nil {
		return nil, nil, err
	}
	select {
	case t.op <- struct{}{}:
	case <-parent.Done():
		return nil, nil, parent.Err()
	case <-t.ctx.Done():
		return nil, nil, fmt.Errorf("cdp: tab closed")
	}
	if t.closed.Load() {
		<-t.op
		return nil, nil, fmt.Errorf("cdp: tab closed")
	}
	ctx, cancel := context.WithTimeout(t.ctx, timeout)
	stop := context.AfterFunc(parent, cancel)
	if parent.Err() != nil {
		cancel()
	}
	return ctx, func() { stop(); cancel(); <-t.op }, nil
}

// Execute serializes operations per tab, but a canceled waiter never executes.
// A canceled request does not destroy its tab or select another one.
func (t *Tab) Execute(parent context.Context, action string, args Operation) (Result, error) {
	ctx, done, err := t.operationContext(parent)
	if err != nil {
		return Result{}, err
	}
	defer done()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	r := Result{}
	doc, dc := t, ctx
	var frames []protocol.BrowserFrame
	switch action {
	case "observe", "find", "wait", "extract", "click", "hover", "drag", "fill", "select", "scroll", "key", "upload":
		doc, frames, err = t.documentFor(ctx, args)
		if err != nil {
			return Result{}, err
		}
		var cancel func()
		dc, cancel = doc.boundContext(ctx)
		defer cancel()
	default:
		if args.FrameID != "" {
			return Result{}, fmt.Errorf("cdp: %s operates on the whole tab; omit frameId", action)
		}
	}
	switch action {
	case "navigate":
		if err = validURL(args.URL); err == nil {
			var n page.NavigateResult
			n, err = chromedp.Call(ctx, page.Navigate, page.NavigateParams{URL: args.URL})
			if err == nil && n.IsDownload {
				err = fmt.Errorf("cdp: this URL downloads a file; use browser_download")
			}
			if err == nil && n.ErrorText != "" {
				err = fmt.Errorf("cdp: navigation: %s", n.ErrorText)
			}
			if err == nil && !n.IsDownload {
				err = t.waitReady(ctx)
			}
		}
	case "back", "forward":
		var history page.GetNavigationHistoryResult
		history, err = chromedp.Call(ctx, page.GetNavigationHistory, cdproto.Empty{})
		if err == nil {
			index := history.CurrentIndex - 1
			if action == "forward" {
				index = history.CurrentIndex + 1
			}
			if index < 0 || index >= int64(len(history.Entries)) {
				err = fmt.Errorf("cdp: no %s entry", action)
			} else {
				_, err = chromedp.Call(ctx, page.NavigateToHistoryEntry, page.NavigateToHistoryEntryParams{EntryID: history.Entries[index].ID})
				if err == nil {
					err = t.waitReady(ctx)
				}
			}
		}
	case "reload":
		_, err = chromedp.Call(ctx, page.Reload, page.ReloadParams{})
		if err == nil {
			err = t.waitReady(ctx)
		}
	case "present":
		_, err = chromedp.Call(ctx, page.BringToFront, cdproto.Empty{})
	case "observe", "find", "wait":
		for {
			var observation Observation
			observation, err = doc.observe(dc, args)
			observation.Frames = frames
			observation.FrameID = string(doc.documentFrame)
			if doc == t {
				observation.FrameID = frames[0].ID
			}
			for i := range observation.Elements {
				observation.Elements[i].FrameID = observation.FrameID
			}
			if err != nil || action != "wait" || len(observation.Elements) > 0 {
				r.Observation = &observation
				break
			}
			if err = poll(ctx); err != nil {
				break
			}
		}
	case "extract":
		err = doc.ensureWorld(dc)
		if err == nil {
			r.Text, err = worldEval[string](dc, doc, "globalThis.__pilot.extract("+jsonString(args)+")")
		}
	case "screenshot":
		r.PNG, err = chromedp.Run(ctx, chromedp.CaptureScreenshot())
	case "script":
		if len(args.Script) > 100000 {
			err = fmt.Errorf("cdp: script too large")
			break
		}
		// Caller requires explicit approval. Never execute arbitrary script in
		// the reference world, even after approval.
		r.Value, err = chromedp.Run(ctx, chromedp.Evaluate[any](args.Script, chromedp.EvalAwaitPromise, func(p *runtime.EvaluateParams) { p.Timeout = runtime.TimeDelta(5000) }))
	case "click", "hover", "drag", "fill", "select", "scroll", "key", "upload":
		err = doc.interact(dc, action, args)
	default:
		err = fmt.Errorf("cdp: unsupported action %q", action)
	}
	if err != nil {
		return Result{}, err
	}
	t.refreshMetadata(ctx)
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	r.Tab = t.CachedMetadata()
	return r, nil
}

func validURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https" && raw != "about:blank") || (u.Scheme != "about" && u.Host == "") || u.User != nil {
		return fmt.Errorf("cdp: only http(s) URLs and about:blank are allowed; use preview for local files")
	}
	return nil
}
func poll(ctx context.Context) error {
	t := time.NewTimer(50 * time.Millisecond)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
func (t *Tab) waitReady(ctx context.Context) error {
	for {
		ready, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`document.readyState !== "loading"`))
		if err == nil && ready {
			return nil
		}
		if err = poll(ctx); err != nil {
			return err
		}
	}
}
func jsonString(value any) string { b, _ := json.Marshal(value); return string(b) }

func (t *Tab) ensureWorld(ctx context.Context) error {
	generation := t.generation.Load()
	t.metaMu.Lock()
	alive := t.contexts[t.worldID] == t.world
	t.metaMu.Unlock()
	if t.world != "" && alive && t.worldGeneration == generation {
		return nil
	}
	frame, err := chromedp.Call(ctx, page.GetFrameTree, cdproto.Empty{})
	if err != nil {
		return err
	}
	if frame.FrameTree == nil || frame.FrameTree.Frame == nil {
		return fmt.Errorf("cdp: no document")
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return err
	}
	// A fresh world name also invalidates refs after same-document navigation.
	name := "pilot-" + hex.EncodeToString(nonce[:])
	frameID := t.documentFrame
	if frameID == "" {
		frameID = frame.FrameTree.Frame.ID
	}
	world, err := chromedp.Call(ctx, page.CreateIsolatedWorld, page.CreateIsolatedWorldParams{FrameID: frameID, WorldName: name})
	if err != nil {
		return err
	}
	t.metaMu.Lock()
	unique := t.contexts[world.ExecutionContextID]
	t.metaMu.Unlock()
	if unique == "" || generation != t.generation.Load() {
		return fmt.Errorf("cdp: page changed; observe again")
	}
	t.world, t.worldGeneration = unique, generation
	t.worldID, t.worldPrefix = world.ExecutionContextID, t.id+":"+name
	_, err = worldEval[bool](ctx, t, "("+worldSource+")("+jsonString(t.worldPrefix)+")")
	if err != nil {
		t.world = ""
	}
	return err
}
func worldEval[T any](ctx context.Context, t *Tab, expression string) (T, error) {
	return chromedp.Run(ctx, chromedp.Evaluate[T](expression, func(p *runtime.EvaluateParams) { p.UniqueContextID = t.world; p.Timeout = runtime.TimeDelta(5000) }))
}
func (t *Tab) observe(ctx context.Context, args Operation) (Observation, error) {
	if err := t.ensureWorld(ctx); err != nil {
		return Observation{}, err
	}
	return worldEval[Observation](ctx, t, "globalThis.__pilot.observe("+jsonString(args)+")")
}

func (t *Tab) interact(ctx context.Context, action string, args Operation) error {
	if err := t.ensureWorld(ctx); err != nil {
		return err
	}
	if action == "key" {
		return t.key(ctx, args)
	}
	if action == "fill" || action == "select" {
		if _, err := t.interactionPoint(ctx, args.Ref); err != nil {
			return err
		}
		_, err := worldEval[bool](ctx, t, "globalThis.__pilot."+action+"("+jsonString(args)+")")
		return err
	}
	if action == "upload" {
		object, err := worldEval[*runtime.RemoteObject](ctx, t, "globalThis.__pilot.file("+jsonString(args.Ref)+")")
		if err != nil {
			return err
		}
		defer func() {
			cleanup, stop := context.WithTimeout(t.ctx, time.Second)
			defer stop()
			_, _ = chromedp.Call(cleanup, runtime.ReleaseObject, runtime.ReleaseObjectParams{ObjectID: object.ObjectID})
		}()
		_, err = chromedp.Call(ctx, dom.SetFileInputFiles, dom.SetFileInputFilesParams{Files: args.Paths, ObjectID: object.ObjectID})
		return err
	}
	if action == "scroll" && args.Ref == "" {
		if !finiteDelta(args.DeltaX) || !finiteDelta(args.DeltaY) {
			return fmt.Errorf("cdp: invalid scroll delta")
		}
		_, err := worldEval[bool](ctx, t, "globalThis.__pilot.scroll("+jsonString(args)+")")
		return err
	}
	point, err := t.interactionPoint(ctx, args.Ref)
	if err != nil {
		return err
	}
	x, y := point.X, point.Y
	ic, inputDone := t.inputContext(ctx)
	defer inputDone()

	switch action {
	case "hover":
		_, err = chromedp.Call(ic, input.DispatchMouseEvent, input.DispatchMouseEventParams{Type: input.DispatchMouseEventType("mouseMoved"), X: x, Y: y})
	case "scroll":
		if !finiteDelta(args.DeltaX) || !finiteDelta(args.DeltaY) {
			return fmt.Errorf("cdp: invalid scroll delta")
		}
		_, err = chromedp.Call(ic, input.DispatchMouseEvent, input.DispatchMouseEventParams{Type: input.DispatchMouseEventType("mouseWheel"), X: x, Y: y, DeltaX: args.DeltaX, DeltaY: args.DeltaY})
	case "click", "drag":
		button := args.Button
		if button == "" {
			button = "left"
		}
		if button != "left" && button != "right" && button != "middle" {
			return fmt.Errorf("cdp: invalid button")
		}
		count := args.ClickCount
		if count == 0 {
			count = 1
		}
		if count < 1 || count > 2 {
			return fmt.Errorf("cdp: clickCount must be 1 or 2")
		}
		var dest Element
		if action == "drag" {
			dest, err = t.interactionPoint(ctx, args.ToRef)
			if err != nil {
				return err
			}
			// Scrolling the destination can move the source. Require both points
			// to remain visible in the same viewport before beginning the drag.
			point, err = t.stationaryPoint(ctx, args.Ref)
			if err != nil {
				return err
			}
			dest, err = t.stationaryPoint(ctx, args.ToRef)
			if err != nil {
				return err
			}
			x, y = point.X, point.Y
		}
		// Always release, even if cancellation occurs after mousePressed is sent.
		released := false
		defer func() {
			if released {
				return
			}
			root := t.inputTarget()
			cleanup, stop := context.WithTimeout(root.ctx, time.Second)
			defer stop()
			_, _ = chromedp.Call(cleanup, input.DispatchMouseEvent, input.DispatchMouseEventParams{Type: input.DispatchMouseEventType("mouseReleased"), X: x, Y: y, Button: input.MouseButton(button), ClickCount: int64(count)})
			if action == "drag" {
				_, _ = chromedp.Call(cleanup, input.CancelDragging, cdproto.Empty{})
			}
		}()
		err = t.routePointer(ctx, ic, args.Ref, x, y)
		if err != nil {
			return err
		}
		_, err = chromedp.Call(ic, input.DispatchMouseEvent, input.DispatchMouseEventParams{Type: input.DispatchMouseEventType("mousePressed"), X: x, Y: y, Button: input.MouseButton(button), ClickCount: int64(count)})
		if err != nil {
			return err
		}
		if action == "drag" {
			for i := 1; i <= 10; i++ {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				px, py := point.X+(dest.X-point.X)*float64(i)/10, point.Y+(dest.Y-point.Y)*float64(i)/10
				_, err = chromedp.Call(ic, input.DispatchMouseEvent, input.DispatchMouseEventParams{Type: input.DispatchMouseEventType("mouseMoved"), X: px, Y: py, Button: input.MouseButton(button), Buttons: 1})
				if err != nil {
					return err
				}
				x, y = px, py
			}
		}
		_, err = chromedp.Call(ic, input.DispatchMouseEvent, input.DispatchMouseEventParams{Type: input.DispatchMouseEventType("mouseReleased"), X: x, Y: y, Button: input.MouseButton(button), ClickCount: int64(count)})
		released = err == nil
	}
	return err
}
func finiteDelta(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && math.Abs(v) <= 100000 }

func (t *Tab) key(ctx context.Context, args Operation) error {
	if args.Ref != "" {
		if _, err := t.interactionPoint(ctx, args.Ref); err != nil {
			return err
		}
		if _, err := worldEval[bool](ctx, t, "globalThis.__pilot.focus("+jsonString(args.Ref)+")"); err != nil {
			return err
		}
	}
	ic, inputDone := t.inputContext(ctx)
	defer inputDone()
	var modifiers int64
	for _, m := range args.Modifiers {
		switch strings.ToLower(m) {
		case "alt":
			modifiers |= 1
		case "control", "ctrl":
			modifiers |= 2
		case "meta", "command":
			modifiers |= 4
		case "shift":
			modifiers |= 8
		default:
			return fmt.Errorf("cdp: unknown modifier")
		}
	}
	key := args.Key
	keys := map[string]int64{"Enter": 13, "Tab": 9, "Escape": 27, "Backspace": 8, "Delete": 46, "ArrowLeft": 37, "ArrowUp": 38, "ArrowRight": 39, "ArrowDown": 40, "Home": 36, "End": 35, "PageUp": 33, "PageDown": 34, " ": 32}
	vk, ok := keys[key]
	if !ok {
		if len(key) != 1 || key[0] < 32 || key[0] > 126 {
			return fmt.Errorf("cdp: unsupported key; use fill for text")
		}
		vk = int64(strings.ToUpper(key)[0])
	}
	p := input.DispatchKeyEventParams{Type: input.DispatchKeyEventType("keyDown"), Key: key, WindowsVirtualKeyCode: vk, Modifiers: modifiers}
	if modifiers&7 == 0 && len(key) == 1 {
		p.Text = key
	}
	defer func() {
		root := t.inputTarget()
		cleanup, stop := context.WithTimeout(root.ctx, time.Second)
		defer stop()
		p.Type = input.DispatchKeyEventType("keyUp")
		p.Text = ""
		_, _ = chromedp.Call(cleanup, input.DispatchKeyEvent, p)
	}()
	_, err := chromedp.Call(ic, input.DispatchKeyEvent, p)
	return err
}
