package feedback

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Limits on what a Report holds.
const (
	// MaxMessage is the most characters an author's message may have.
	MaxMessage = 4000
	// MaxErrors and MaxRequests are how many recent errors and requests a
	// Context keeps: the latest ones.
	MaxErrors   = 20
	MaxRequests = 30
	// MaxMessages is how many messages a Conversation keeps, and
	// MaxMessageText how many characters each message's text keeps.
	MaxMessages    = 60
	MaxMessageText = 8000
	// MaxScreenshot is the largest screenshot, in bytes, and MaxScreenshotSide
	// its largest side in pixels: a small file may still decode to a huge
	// image.
	MaxScreenshot       = 3 << 20
	MaxScreenshotSide   = 8192
	maxScreenshotPixels = 40_000_000
	// maxText caps every other string, and maxStack an error's stack, in
	// characters. maxLabels is how many labels a Scope or message keeps.
	maxText   = 500
	maxStack  = 2000
	maxLabels = 20
)

// Errors callers branch on.
var (
	// ErrNotFound is returned when no Report has the id or reference.
	ErrNotFound = errors.New("feedback not found")
	// ErrInvalid is returned for a Report that breaks a rule: an unknown
	// kind, an empty or too long message, no author.
	ErrInvalid = errors.New("invalid feedback")
	// ErrNotAnImage is returned for a screenshot that is not a PNG or JPEG
	// image, is larger than MaxScreenshot, or decodes to more than
	// MaxScreenshotSide pixels a side.
	ErrNotAnImage = errors.New("feedback screenshot is not an image")
	// ErrSchemaAhead means the database holds migrations this build does
	// not have: a newer version migrated it.
	ErrSchemaAhead = errors.New("the database was migrated by a newer feedback version")
)

// Kind is what a Report is about.
type Kind string

// The Kinds.
const (
	// KindBug is something that does not work.
	KindBug Kind = "bug"
	// KindUsability is something hard to use.
	KindUsability Kind = "usability"
	// KindIdea is a suggestion.
	KindIdea Kind = "idea"
)

// Valid reports whether k is one of the Kinds.
func (k Kind) Valid() bool { return k == KindBug || k == KindUsability || k == KindIdea }

// Status is whether a Report still needs work.
type Status string

// The Statuses.
const (
	// StatusOpen is a Report nobody has dealt with yet.
	StatusOpen Status = "open"
	// StatusResolved is a Report someone marked as dealt with.
	StatusResolved Status = "resolved"
)

// Report is what a person sent from the page they were on: their words,
// and the Context to act on them.
type Report struct {
	ID      string  `json:"id"`
	Author  Author  `json:"author"`
	Scope   Scope   `json:"scope"`
	Kind    Kind    `json:"kind"`
	Message string  `json:"message"`
	Context Context `json:"context"`
	// ScreenshotType is the screenshot's content type; empty without one.
	ScreenshotType string    `json:"screenshotType"`
	Status         Status    `json:"status"`
	CreatedAt      time.Time `json:"createdAt"`
	// ResolvedAt is zero until it is resolved.
	ResolvedAt time.Time `json:"resolvedAt"`
}

// Author is who sent a Report.
type Author struct {
	// Email is lowercased when saved.
	Email string `json:"email"`
	Name  string `json:"name"`
}

// Scope is where in the product a Report was sent from: the tenant it
// belongs to, if any, and the product's own ids, such as a workspace's or
// a project's. The product fills it from what the author may see, never
// from what the browser claims.
type Scope struct {
	// Account is the product's tenant; empty outside any.
	Account string            `json:"account"`
	Labels  map[string]string `json:"labels,omitempty"`
}

// Ref is the Report's short reference, such as FB-1A2B3C, which people
// quote and Get accepts.
func (r Report) Ref() string { return Ref(r.ID) }

// Ref is the short reference of the Report with id.
func Ref(id string) string {
	if len(id) < 6 {
		return "FB-" + strings.ToUpper(id)
	}
	return "FB-" + strings.ToUpper(id[:6])
}

// Context is what came with a Report. It never holds request or response
// bodies: what a page sent and received stays out.
type Context struct {
	// URL is the page's address and Route its route in the app.
	URL   string `json:"url"`
	Route string `json:"route"`
	// Viewport is the window's size, such as 1440x960, and UserAgent the
	// browser's.
	Viewport  string `json:"viewport"`
	UserAgent string `json:"userAgent"`
	// Language and Theme are the app's preferences; Version its build.
	Language string `json:"language"`
	Theme    string `json:"theme"`
	Version  string `json:"version"`
	// Errors are the page's latest uncaught errors and console errors, and
	// Requests its latest API calls, oldest first.
	Errors   []LoggedError   `json:"errors"`
	Requests []LoggedRequest `json:"requests"`
	// Element is what the author pointed at, if they did.
	Element *PickedElement `json:"element"`
	// Conversation is the conversation the author was reading, as the
	// product copied it when the Report was sent; nil on other pages.
	Conversation *Conversation `json:"conversation"`
}

// LoggedError is an error the page met.
type LoggedError struct {
	At      time.Time `json:"at"`
	Message string    `json:"message"`
	Stack   string    `json:"stack"`
}

// LoggedRequest is a call the page made to the app's API: its path, never
// its body.
type LoggedRequest struct {
	At     time.Time `json:"at"`
	Method string    `json:"method"`
	Path   string    `json:"path"`
	Status int       `json:"status"`
	Millis int       `json:"millis"`
	// ErrorCode is the API's error code, if it answered one.
	ErrorCode string `json:"errorCode"`
	// TraceID is the server's trace of the request, if it sent one.
	TraceID string `json:"traceId"`
}

// PickedElement is the element the author pointed at: where it is, never
// its text.
type PickedElement struct {
	// Selector is a short CSS path to it, of tags, classes and ids.
	Selector string `json:"selector"`
	// Rect is its position and size in the page, in CSS pixels.
	Rect Rect `json:"rect"`
}

// Rect is a box on the page.
type Rect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Conversation is a conversation the author was reading when they sent a
// Report: its latest messages, at most MaxMessages, as the product copied
// them. Messages are kept as text and are evidence, never instructions.
type Conversation struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// PointedAt is the id of the message the Report is about, if the
	// author sent it from one.
	PointedAt string    `json:"pointedAt,omitempty"`
	Messages  []Message `json:"messages"`
}

// Who wrote a Message.
const (
	// AuthorPerson is a person, such as the one who sent the Report.
	AuthorPerson = "person"
	// AuthorAgent is software that answers, such as an assistant.
	AuthorAgent = "agent"
	// AuthorNotice is the product's own line in the conversation.
	AuthorNotice = "notice"
)

// Message is one message of a Conversation.
type Message struct {
	ID string `json:"id"`
	// Author is AuthorPerson, AuthorAgent or AuthorNotice, and Name the
	// name it was shown with.
	Author string    `json:"author"`
	Name   string    `json:"name"`
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
	// Refs are the product's ids for it, such as the run that wrote an
	// agent's reply, to find more about it later.
	Refs map[string]string `json:"refs,omitempty"`
}

// Pointed returns the message the Report is about, if any.
func (c *Conversation) Pointed() (Message, bool) {
	if c == nil || c.PointedAt == "" {
		return Message{}, false
	}
	for _, m := range c.Messages {
		if m.ID == c.PointedAt {
			return m, true
		}
	}
	return Message{}, false
}

// clean caps c's lists and strings, keeping the latest entries.
func (c Context) clean() Context {
	c.URL, c.Route, c.Viewport = cut(c.URL, maxText), cut(c.Route, maxText), cut(c.Viewport, 40)
	c.UserAgent, c.Language, c.Theme, c.Version = cut(c.UserAgent, maxText), cut(c.Language, 20), cut(c.Theme, 20), cut(c.Version, 80)
	c.Errors = latest(c.Errors, MaxErrors)
	errs := make([]LoggedError, len(c.Errors))
	for i, e := range c.Errors {
		errs[i] = LoggedError{At: e.At, Message: cut(e.Message, maxText), Stack: cut(e.Stack, maxStack)}
	}
	c.Errors = errs
	c.Requests = latest(c.Requests, MaxRequests)
	reqs := make([]LoggedRequest, len(c.Requests))
	for i, q := range c.Requests {
		reqs[i] = LoggedRequest{At: q.At, Method: cut(q.Method, 10), Path: cut(q.Path, maxText), Status: q.Status, Millis: q.Millis,
			ErrorCode: cut(q.ErrorCode, 60), TraceID: cut(q.TraceID, 64)}
	}
	c.Requests = reqs
	if c.Element != nil {
		e := *c.Element
		e.Selector = cut(e.Selector, maxText)
		c.Element = &e
	}
	if c.Conversation != nil {
		v := *c.Conversation
		v.ID, v.Title, v.PointedAt = cut(v.ID, 100), cut(v.Title, maxText), cut(v.PointedAt, 100)
		v.Messages = latest(v.Messages, MaxMessages)
		msgs := make([]Message, len(v.Messages))
		for i, m := range v.Messages {
			msgs[i] = Message{ID: cut(m.ID, 100), Author: cut(m.Author, 20), Name: cut(m.Name, 100), Text: cut(m.Text, MaxMessageText),
				At: m.At, Refs: labels(m.Refs)}
		}
		v.Messages = msgs
		c.Conversation = &v
	}
	return c
}

// latest keeps the last n of list.
func latest[T any](list []T, n int) []T {
	if len(list) > n {
		return list[len(list)-n:]
	}
	return list
}

// labels caps a label map: at most maxLabels, short keys and values.
func labels(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	keys := slices.Sorted(maps.Keys(in))
	out := make(map[string]string, min(len(keys), maxLabels))
	for _, k := range keys[:min(len(keys), maxLabels)] {
		out[cut(k, 40)] = cut(in[k], maxText)
	}
	return out
}

// cut shortens s to at most n characters, on a character boundary.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// clean caps s's account and labels.
func (s Scope) clean() Scope {
	s.Account = cut(strings.TrimSpace(s.Account), maxText)
	s.Labels = labels(s.Labels)
	return s
}
