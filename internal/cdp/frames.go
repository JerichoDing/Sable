package cdp

import (
	"context"
	"fmt"
	"strings"
	"time"

	cdproto "github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/dom"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"mygo-pilot/internal/protocol"
)

// frameTree only attaches iframe targets reached from this owned page. Target
// URLs are never used as ownership evidence. The tab operation gate guards all
// document maps; event listeners only update each document's metadata mutex.
func (t *Tab) frameTree(ctx context.Context) ([]protocol.BrowserFrame, error) {
	infos, err := chromedp.Targets(ctx)
	if err != nil {
		return nil, err
	}
	remote := map[cdproto.FrameID]bool{}
	for _, info := range infos {
		if info.Type == "iframe" {
			remote[cdproto.FrameID(info.TargetID)] = true
		}
	}
	tree, err := chromedp.Call(ctx, page.GetFrameTree, cdproto.Empty{})
	if err != nil {
		return nil, err
	}
	if t.frameDocuments == nil {
		t.frameDocuments = map[cdproto.FrameID]*Tab{}
	}
	seen := map[cdproto.FrameID]bool{}
	var frames []protocol.BrowserFrame
	var walk func(*page.FrameTree, *Tab, int) error
	walk = func(node *page.FrameTree, parent *Tab, depth int) error {
		if node == nil || node.Frame == nil {
			return fmt.Errorf("cdp: frame disappeared; observe again")
		}
		f := node.Frame
		if seen[f.ID] {
			return nil
		}
		if len(seen) >= 128 || depth > 16 {
			return fmt.Errorf("cdp: frame tree exceeds operation limit")
		}
		seen[f.ID] = true
		doc := t
		if parent != nil {
			doc = t.frameDocuments[f.ID]
			if doc != nil && (doc.frameOOPIF != remote[f.ID] || doc.frameParent != parent || doc.frameDetached()) {
				doc.cancel()
				delete(t.frameDocuments, f.ID)
				doc = nil
			}
			if doc == nil {
				doc = &Tab{id: t.id, documentFrame: f.ID, inputRoot: t, frameParent: parent, frameOOPIF: remote[f.ID], contexts: map[runtime.ExecutionContextID]string{}}
				if doc.frameOOPIF {
					doc.ctx, doc.cancel = chromedp.NewContext(t.ctx, chromedp.WithTargetID(target.ID(f.ID)), chromedp.WithDetachOnCancel(), chromedp.WithListener(doc.onEvent))
					// First Run must use the lifetime context. The operation's cancellation
					// detaches an unfinished attachment, without closing the iframe target.
					stop := context.AfterFunc(ctx, doc.cancel)
					_, err = chromedp.Call(doc.ctx, page.GetFrameTree, cdproto.Empty{})
					stop()
					if err != nil || ctx.Err() != nil {
						doc.cancel()
						return fmt.Errorf("cdp: attach frame: %w", firstError(ctx.Err(), err))
					}
				} else {
					doc.ctx, doc.cancel = context.WithCancel(parent.ctx)
					if err = chromedp.Listen(doc.ctx, doc.onEvent); err != nil {
						doc.cancel()
						return err
					}
				}
				t.frameDocuments[f.ID] = doc
			}
		}
		parentID := ""
		if parent != nil {
			parentID = string(f.ParentID)
			if parentID == "" {
				parentID = string(parent.documentFrame)
			}
		}
		children := node.ChildFrames
		if parent != nil && doc.frameOOPIF {
			fc, done := doc.boundContext(ctx)
			defer done()
			subtree, e := chromedp.Call(fc, page.GetFrameTree, cdproto.Empty{})
			if e != nil {
				return e
			}
			if subtree.FrameTree == nil || subtree.FrameTree.Frame == nil || subtree.FrameTree.Frame.ID != f.ID {
				return fmt.Errorf("cdp: frame changed; observe again")
			}
			children = subtree.FrameTree.ChildFrames
			f = subtree.FrameTree.Frame
		}
		if parent != nil && doc.frameLoader != f.LoaderID {
			doc.generation.Add(1)
			doc.frameLoader = f.LoaderID
		}
		frames = append(frames, protocol.BrowserFrame{ID: string(f.ID), ParentID: parentID, URL: f.URL, Name: f.Name})
		for _, child := range children {
			if err := walk(child, doc, depth+1); err != nil {
				return err
			}
		}
		// Page.getFrameTree omits remote children. Chrome's target graph
		// supplies their parent frame; also confirm the owning DOM node before
		// attaching. Never infer this relationship from matching URLs.
		for _, info := range infos {
			if info.Type != "iframe" || info.ParentFrameID != f.ID || seen[cdproto.FrameID(info.TargetID)] {
				continue
			}
			pc, done := doc.boundContext(ctx)
			_, e := chromedp.Call(pc, dom.GetFrameOwner, dom.GetFrameOwnerParams{FrameID: cdproto.FrameID(info.TargetID)})
			done()
			if e != nil {
				return fmt.Errorf("cdp: remote frame owner changed: %w", e)
			}
			remoteNode := &page.FrameTree{Frame: &cdproto.Frame{ID: cdproto.FrameID(info.TargetID), ParentID: f.ID, URL: info.URL}}
			if err := walk(remoteNode, doc, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err = walk(tree.FrameTree, nil, 0); err != nil {
		return nil, err
	}
	for id, doc := range t.frameDocuments {
		if !seen[id] {
			doc.cancel()
			delete(t.frameDocuments, id)
		}
	}
	return frames, nil
}

func firstError(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
func (t *Tab) boundContext(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(t.ctx)
	stop := context.AfterFunc(parent, cancel)
	if parent.Err() != nil {
		cancel()
	}
	return ctx, func() { stop(); cancel() }
}

func (t *Tab) documentFor(ctx context.Context, args Operation) (*Tab, []protocol.BrowserFrame, error) {
	frames, err := t.frameTree(ctx)
	if err != nil {
		return nil, nil, err
	}
	doc := t
	if args.FrameID != "" && args.FrameID != frames[0].ID {
		doc = t.frameDocuments[cdproto.FrameID(args.FrameID)]
		if doc == nil {
			return nil, nil, fmt.Errorf("cdp: frame is not in this tab; observe again")
		}
	}
	if args.Ref != "" {
		found := (*Tab)(nil)
		if t.worldPrefix != "" && strings.HasPrefix(args.Ref, t.worldPrefix+":") {
			found = t
		}
		for _, f := range t.frameDocuments {
			if f.worldPrefix != "" && strings.HasPrefix(args.Ref, f.worldPrefix+":") {
				found = f
				break
			}
		}
		if found == nil {
			return nil, nil, fmt.Errorf("cdp: stale or foreign frame reference; observe again")
		}
		if args.FrameID != "" && doc != found {
			return nil, nil, fmt.Errorf("cdp: reference does not belong to selected frame")
		}
		doc = found
	}
	return doc, frames, nil
}

// ownerCall executes trusted geometry code in the parent's isolated world.
// ResolveNode is scoped to that world's execution context, never page globals.
func (t *Tab) ownerCall(ctx context.Context, fn string) (Element, error) {
	parent := t.frameParent
	pc, done := parent.boundContext(ctx)
	defer done()
	if err := parent.ensureWorld(pc); err != nil {
		return Element{}, err
	}
	owner, err := chromedp.Call(pc, dom.GetFrameOwner, dom.GetFrameOwnerParams{FrameID: t.documentFrame})
	if err != nil {
		return Element{}, err
	}
	object, err := chromedp.Call(pc, dom.ResolveNode, dom.ResolveNodeParams{BackendNodeID: owner.BackendNodeID, ExecutionContextID: parent.worldID})
	if err != nil {
		return Element{}, err
	}
	if object.Object == nil {
		return Element{}, fmt.Errorf("cdp: frame owner disappeared")
	}
	defer func() {
		c, cancel := context.WithTimeout(parent.ctx, time.Second)
		defer cancel()
		_, _ = chromedp.Call(c, runtime.ReleaseObject, runtime.ReleaseObjectParams{ObjectID: object.Object.ObjectID})
	}()
	return chromedp.Run(pc, chromedp.CallFunctionOn[Element](fn, func(p *runtime.CallFunctionOnParams) { p.ObjectID = object.Object.ObjectID }))
}

func (t *Tab) prepareFrame(ctx context.Context) error {
	if t.frameParent == nil {
		return nil
	}
	if err := t.frameParent.prepareFrame(ctx); err != nil {
		return err
	}
	_, err := t.ownerCall(ctx, `function(){this.scrollIntoView({block:"center",inline:"center",behavior:"instant"});return {x:0,y:0}}`)
	return err
}

// Input uses the nearest CDP target's viewport CSS pixels. Validate every
// ancestor in the page, while retaining coordinates at that target boundary.
// Sending page-root coordinates through another renderer can misroute input.
// Scale and borders are supported; rotated/perspective ancestors fail explicitly.
// Each ancestor performs a hit test to reject overlays.
func (t *Tab) inputPoint(ctx context.Context, p Element) (Element, error) {
	var targetPoint *Element
	for doc := t; doc.frameParent != nil; doc = doc.frameParent {
		if doc.frameOOPIF && targetPoint == nil {
			local := p
			targetPoint = &local
		}
		fn := `function(){
   for(let e=this;e;e=e.parentElement){const s=getComputedStyle(e);if(s.perspective!=="none")throw Error("Perspective iframe requires a fresh visual interaction");if(s.transform!=="none"){const m=new DOMMatrix(s.transform);if(!m.is2D||Math.abs(m.b)>1e-6||Math.abs(m.c)>1e-6||m.a<=0||m.d<=0)throw Error("Rotated iframe is not supported by element coordinates");}}
   const p=` + jsonString(p) + `,r=this.getBoundingClientRect();
   if(!this.isConnected||this.offsetWidth<=0||this.offsetHeight<=0)throw Error("Frame disappeared");
   const x=r.left+(this.clientLeft+p.x)*r.width/this.offsetWidth,y=r.top+(this.clientTop+p.y)*r.height/this.offsetHeight;
   if(p.x<0||p.y<0||p.x>this.clientWidth||p.y>this.clientHeight)throw Error("Point outside frame viewport");
   const hit=this.getRootNode().elementFromPoint(x,y);
   if(hit!==this)throw Error("Frame obscured; observe again");
   return {x,y};}`
		next, err := doc.ownerCall(ctx, fn)
		if err != nil {
			return Element{}, err
		}
		p.X, p.Y = next.X, next.Y
	}
	if targetPoint != nil {
		return *targetPoint, nil
	}
	return p, nil
}

func (t *Tab) interactionPoint(ctx context.Context, ref string) (Element, error) {
	if err := t.prepareFrame(ctx); err != nil {
		return Element{}, err
	}
	p, err := worldEval[Element](ctx, t, "globalThis.__pilot.point("+jsonString(ref)+")")
	if err != nil {
		return Element{}, err
	}

	return t.inputPoint(ctx, p)
}

func (t *Tab) inputTarget() *Tab {
	for doc := t; doc != nil; doc = doc.frameParent {
		if doc.frameOOPIF || doc.frameParent == nil {
			return doc
		}
	}
	return t
}
func (t *Tab) inputContext(parent context.Context) (context.Context, func()) {
	return t.inputTarget().boundContext(parent)
}

// Confirm actual pointer routing before pressing. DOM geometry and input
// routing can change between requests; bounded pointer moves verify that the
// intended document receives the event, without issuing a speculative click.
// No click is sent if the intended document never receives the pointer.
func (t *Tab) routePointer(ctx, inputCtx context.Context, ref string, x, y float64) error {
	if t.inputRoot == nil {
		_, err := chromedp.Call(inputCtx, input.DispatchMouseEvent, input.DispatchMouseEventParams{Type: "mouseMoved", X: x, Y: y})
		return err
	}
	if _, err := worldEval[bool](ctx, t, "globalThis.__pilot.pointerStart("+jsonString(ref)+")"); err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(t.ctx, time.Second)
		defer cancel()
		_, _ = worldEval[bool](cleanup, t, "globalThis.__pilot.pointerStop()")
	}()
	watch, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for {
		ic, done := t.inputContext(watch)
		_, err := chromedp.Call(ic, input.DispatchMouseEvent, input.DispatchMouseEventParams{Type: "mouseMoved", X: x, Y: y})
		done()
		if err != nil {
			return err
		}
		dc, done := t.boundContext(watch)
		ready, err := worldEval[bool](dc, t, "globalThis.__pilot.pointerReady()")
		done()
		if err != nil {
			return err
		}
		if ready {
			return nil
		}
		if err := poll(watch); err != nil {
			return fmt.Errorf("cdp: pointer did not reach frame element; observe again: %w", err)
		}
	}
}

func (t *Tab) frameDetached() bool {
	if t.ctx.Err() != nil {
		return true
	}
	if t.frameOOPIF {
		ch, err := chromedp.Detached(t.ctx)
		if err != nil {
			return true
		}
		select {
		case <-ch:
			return true
		default:
		}
	}
	return false
}
func (t *Tab) stationaryPoint(ctx context.Context, ref string) (Element, error) {
	p, err := worldEval[Element](ctx, t, "globalThis.__pilot.point("+jsonString(ref)+",false)")
	if err != nil {
		return Element{}, err
	}
	return t.inputPoint(ctx, p)
}
