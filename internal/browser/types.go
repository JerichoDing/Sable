package browser

import (
	"sable/internal/protocol"
	"time"
)

// ExecutionSource identifies who initiated browser work in a session.
type ExecutionSource string

const (
	SourceUser       ExecutionSource = "user"
	SourceAutomation ExecutionSource = "automation"
	SourceDelegation ExecutionSource = "delegation"
)

// TabMetadata is the domain representation of a managed browser tab.
// Its JSON tags align with Plan 02's BrowserTab protocol extension.
type TabMetadata struct {
	ID               string `json:"id"`
	URL              string `json:"url"`
	Title            string `json:"title"`
	Loading          bool   `json:"loading,omitempty"`
	CanGoBack        bool   `json:"canGoBack,omitempty"`
	CanGoForward     bool   `json:"canGoForward,omitempty"`
	Generation       uint64 `json:"generation"`
	Closed           bool   `json:"closed,omitempty"`
	Retained         bool   `json:"retained"`                   // false = Quiet Mode draft tab (hidden from retained tab bar, reclaimed at run end)
	OpenedByAgent    bool   `json:"openedByAgent,omitempty"`
	OpenedByPopup    bool   `json:"openedByPopup,omitempty"`
	LocalPreviewPath string `json:"localPreviewPath,omitempty"` // canonical local path for same-path preview reuse
}

// ToProtocol converts TabMetadata to the current wire protocol.BrowserTab.
func (m TabMetadata) ToProtocol() protocol.BrowserTab {
	return protocol.BrowserTab{
		ID:               m.ID,
		Title:            m.Title,
		URL:              m.URL,
		Loading:          m.Loading,
		CanGoBack:        m.CanGoBack,
		CanGoForward:     m.CanGoForward,
		Generation:       m.Generation,
		Closed:           m.Closed,
		Retained:         m.Retained,
		OpenedByAgent:    m.OpenedByAgent,
		OpenedByPopup:    m.OpenedByPopup,
		LocalPreviewPath: m.LocalPreviewPath,
	}
}

// Element represents an observed or matched DOM element.
type Element struct {
	Ref      string  `json:"ref"`
	FrameID  string  `json:"frameId,omitempty"`
	Role     string  `json:"role"`
	Name     string  `json:"name"`
	Tag      string  `json:"tag,omitempty"`
	Editable bool    `json:"editable,omitempty"`
	Disabled bool    `json:"disabled,omitempty"`
	X        float64 `json:"x,omitempty"`
	Y        float64 `json:"y,omitempty"`
	Width    float64 `json:"width,omitempty"`
	Height   float64 `json:"height,omitempty"`
}

func (e Element) ToProtocol() protocol.BrowserElement {
	return protocol.BrowserElement{
		Ref:      e.Ref,
		FrameID:  e.FrameID,
		Role:     e.Role,
		Name:     e.Name,
		Tag:      e.Tag,
		Editable: e.Editable,
		Disabled: e.Disabled,
		X:        e.X,
		Y:        e.Y,
		Width:    e.Width,
		Height:   e.Height,
	}
}

// Observation is the structured accessibility snapshot returned by observe/find.
// Observe intentionally omits the legacy 30KB full-page innerText dump.
type Observation struct {
	FrameID    string    `json:"frameId,omitempty"`
	Title      string    `json:"title"`
	URL        string    `json:"url"`
	Generation uint64    `json:"generation,omitempty"`
	Text       string    `json:"text,omitempty"`
	Elements   []Element `json:"elements"`
	Total      int       `json:"total,omitempty"`
	Truncated  bool      `json:"truncated"`
}

func (o *Observation) ToProtocol() *protocol.BrowserObservation {
	if o == nil {
		return nil
	}
	elems := make([]protocol.BrowserElement, len(o.Elements))
	for i, e := range o.Elements {
		elems[i] = e.ToProtocol()
	}
	return &protocol.BrowserObservation{
		FrameID:   o.FrameID,
		Title:     o.Title,
		URL:       o.URL,
		Text:      o.Text,
		Elements:  elems,
		Truncated: o.Truncated,
	}
}

// WaitResult reports the outcome of browser_wait_for or the wait phase of browser_act.
type WaitResult struct {
	Matched   bool   `json:"matched"`
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	ElapsedMS int64  `json:"elapsedMs"`
	URL       string `json:"url,omitempty"`
	Count     int    `json:"count,omitempty"`
}

// ScrollPosition captures scroll geometry before or after a scroll operation.
type ScrollPosition struct {
	ScrollTop    float64 `json:"scrollTop"`
	ScrollLeft   float64 `json:"scrollLeft"`
	ScrollHeight float64 `json:"scrollHeight"`
	ScrollWidth  float64 `json:"scrollWidth"`
	ClientHeight float64 `json:"clientHeight"`
	ClientWidth  float64 `json:"clientWidth"`
}

// ScrollResult reports before/after scroll geometry and whether scrolling moved.
type ScrollResult struct {
	Target string         `json:"target,omitempty"`
	Before ScrollPosition `json:"before"`
	After  ScrollPosition `json:"after"`
	Moved  bool           `json:"moved"`
}

// DomActionResult reports the outcome of browser_dom_action (focus/fill/click/inspect).
// ValuePreview is explicitly nil for password inputs.
type DomActionResult struct {
	Action       string  `json:"action"`
	Selector     string  `json:"selector"`
	Tag          string  `json:"tag,omitempty"`
	Role         string  `json:"role,omitempty"`
	Name         string  `json:"name,omitempty"`
	Editable     bool    `json:"editable,omitempty"`
	Disabled     bool    `json:"disabled,omitempty"`
	Visible      bool    `json:"visible,omitempty"`
	InShadowDOM  bool    `json:"inShadowDom,omitempty"`
	ValuePreview *string `json:"valuePreview"`
}

// ExtractResult holds bounded plain-text or Markdown extraction output.
type ExtractResult struct {
	Format    string `json:"format"`
	Text      string `json:"text"`
	Chars     int    `json:"chars"`
	Truncated bool   `json:"truncated,omitempty"`
}

// SelectOptionResult reports selected option values and labels.
type SelectOptionResult struct {
	Selector string   `json:"selector,omitempty"`
	Selected []string `json:"selected"`
	Labels   []string `json:"labels,omitempty"`
}

// UploadFilePayload is a host-authorized file payload injected via DataTransfer + File.
// It is never deserialized from untrusted JSON arguments.
type UploadFilePayload struct {
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	Base64   string `json:"base64"`
	Size     int64  `json:"size"`
}

// DownloadRecord records native download lifecycle events from OnWillDownload/OnDownloadDone.
type DownloadRecord struct {
	ID            string    `json:"id"`
	TabID         string    `json:"tabId"`
	URL           string    `json:"url"`
	SuggestedName string    `json:"suggestedName,omitempty"`
	Path          string    `json:"path,omitempty"`
	Status        string    `json:"status"` // started | completed | failed | blocked
	Error         string    `json:"error,omitempty"`
	At            time.Time `json:"at"`
}

// TraceEntry is a privacy-safe diagnostic trace entry (never raw secrets or page body).
type TraceEntry struct {
	Kind      string    `json:"kind"` // action | download | popup | lifecycle | error
	SessionID string    `json:"sessionId,omitempty"`
	TabID     string    `json:"tabId,omitempty"`
	Action    string    `json:"action,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	Failed    bool      `json:"failed,omitempty"`
	At        time.Time `json:"at"`
}

// UserContext is the lightweight user browsing focus injected into PromptRequest.
// It intentionally excludes page body text.
type UserContext struct {
	ActiveTabID string `json:"activeTabId"`
	URL         string `json:"url"`
	Title       string `json:"title"`
}

// Operation is the unified argument struct for all 23 browser_* actions.
// It is a strict superset of protocol.BrowserOperation.
type Operation struct {
	TabID      string   `json:"tabId,omitempty"`
	FrameID    string   `json:"frameId,omitempty"`
	URL        string   `json:"url,omitempty"`
	Present    bool     `json:"present,omitempty"`
	Ref        string   `json:"ref,omitempty"`
	ToRef      string   `json:"toRef,omitempty"`
	SourceRef  string   `json:"sourceRef,omitempty"`
	TargetRef  string   `json:"targetRef,omitempty"`
	Query      string   `json:"query,omitempty"`
	Selector   string   `json:"selector,omitempty"`
	Text       string   `json:"text,omitempty"`
	Key        string   `json:"key,omitempty"`
	Modifiers  []string `json:"modifiers,omitempty"`
	Button     string   `json:"button,omitempty"`
	ClickCount int      `json:"clickCount,omitempty"`
	DeltaX     float64  `json:"deltaX,omitempty"`
	DeltaY     float64  `json:"deltaY,omitempty"`
	Position   string   `json:"position,omitempty"` // "top" | "bottom"
	Values     []string `json:"values,omitempty"`
	Value      string   `json:"value,omitempty"`
	Label      string   `json:"label,omitempty"`
	Index      *int     `json:"index,omitempty"`
	Paths      []string `json:"paths,omitempty"`
	FilePaths  []string `json:"filePaths,omitempty"`
	Script     string   `json:"script,omitempty"`
	Path       string   `json:"path,omitempty"`
	HTML       string   `json:"html,omitempty"`

	// Observe / Find
	MaxElements int    `json:"maxElements,omitempty"`
	Role        string `json:"role,omitempty"`
	Name        string `json:"name,omitempty"`
	Exact       bool   `json:"exact,omitempty"`
	MaxResults  int    `json:"maxResults,omitempty"`

	// Wait / Act
	WaitKind  string `json:"waitKind,omitempty"`
	WaitValue string `json:"waitValue,omitempty"`
	Kind      string `json:"kind,omitempty"`
	TimeoutMS int    `json:"timeoutMs,omitempty"`

	// DomAction
	DomAction string `json:"domAction,omitempty"`
	Action    string `json:"action,omitempty"`

	// Extract
	Format   string `json:"format,omitempty"` // "text" | "markdown"
	MaxChars int    `json:"maxChars,omitempty"`

	// Internal hydrated upload payloads populated exclusively by Service after
	// realpath whitelist authorization. Never accepted from JSON.
	UploadFiles []UploadFilePayload `json:"-"`
}

func operationFromProtocol(op protocol.BrowserOperation) Operation {
	return Operation{
		TabID:      op.TabID,
		FrameID:    op.FrameID,
		URL:        op.URL,
		Ref:        op.Ref,
		ToRef:      op.ToRef,
		Query:      op.Query,
		Selector:   op.Selector,
		Text:       op.Text,
		Key:        op.Key,
		Modifiers:  op.Modifiers,
		Button:     op.Button,
		ClickCount: op.ClickCount,
		DeltaX:     op.DeltaX,
		DeltaY:     op.DeltaY,
		Values:     op.Values,
		Paths:      op.Paths,
		Script:     op.Script,
		Path:       op.Path,
		HTML:       op.HTML,
	}
}

// Result is returned by Tab.Execute and Service.Handle.
// Its JSON tags align with Plan 02's BrowserResult protocol extension.
type Result struct {
	Tab             *TabMetadata        `json:"tab,omitempty"`
	Tabs            []TabMetadata       `json:"tabs,omitempty"`
	ActiveTabID     string              `json:"activeTabId,omitempty"`
	AgentTabID      string              `json:"agentTabId,omitempty"`
	Observation     *Observation        `json:"observation,omitempty"`
	Matched         []Element           `json:"matched,omitempty"`
	Wait            *WaitResult         `json:"wait,omitempty"`
	DomResult       *DomActionResult    `json:"domResult,omitempty"`
	ScrollResult    *ScrollResult       `json:"scrollResult,omitempty"`
	ExtractResult   *ExtractResult      `json:"extractResult,omitempty"`
	SelectResult    *SelectOptionResult `json:"selectResult,omitempty"`
	Text            string              `json:"text,omitempty"`
	Value           any                 `json:"value,omitempty"`
	ArtifactPath    string              `json:"artifactPath,omitempty"`
	ImageBase64     string              `json:"imageBase64,omitempty"`
	MimeType        string              `json:"mimeType,omitempty"`
	PNG             []byte              `json:"-"`
	ExecutionSource ExecutionSource     `json:"executionSource,omitempty"`
	Trace           []TraceEntry        `json:"trace,omitempty"`
	Downloads       []DownloadRecord    `json:"downloads,omitempty"`
	Presented       bool                `json:"presented,omitempty"`
	Reused          bool                `json:"reused,omitempty"`
	Truncated       bool                `json:"truncated,omitempty"`
}

// ToProtocol converts Result to the current wire protocol.BrowserResult.
func (r Result) ToProtocol() protocol.BrowserResult {
	out := protocol.BrowserResult{
		ActiveTabID:  r.ActiveTabID,
		Observation:  r.Observation.ToProtocol(),
		Text:         r.Text,
		Value:        r.Value,
		ArtifactPath: r.ArtifactPath,
		ImageBase64:  r.ImageBase64,
		MimeType:     r.MimeType,
	}
	if r.Tab != nil {
		t := r.Tab.ToProtocol()
		out.Tab = &t
	}
	if r.Tabs != nil {
		out.Tabs = make([]protocol.BrowserTab, len(r.Tabs))
		for i, tab := range r.Tabs {
			out.Tabs[i] = tab.ToProtocol()
		}
	}
	return out
}
