package feedback_test

import (
	"fmt"
	"strings"

	"github.com/andrebires/feedback-kit"
)

// A person sends a Report from a page, and a coding agent reads it as
// Markdown.
func ExampleMarkdown() {
	r := feedback.Report{
		ID:      "2a7f9c1e-5b3d-4e8f-9a01-23456789abcd",
		Kind:    feedback.KindBug,
		Status:  feedback.StatusOpen,
		Message: "The Approve button kept spinning.",
		Context: feedback.Context{Route: "/inbox"},
	}
	md := feedback.Markdown(r, feedback.MarkdownOptions{})
	fmt.Println(r.Ref())
	fmt.Println(strings.SplitN(md, "\n", 2)[0])
	// Output:
	// FB-2A7F9C
	// # Feedback FB-2A7F9C: Bug
}

// A Conversation marks the message the person pointed at.
func ExampleConversation_Pointed() {
	c := &feedback.Conversation{ID: "conv-1", PointedAt: "m2", Messages: []feedback.Message{
		{ID: "m1", Author: feedback.AuthorPerson, Name: "Ana", Text: "Where is my order?"},
		{ID: "m2", Author: feedback.AuthorAgent, Name: "Helper", Text: "It shipped yesterday."},
	}}
	m, ok := c.Pointed()
	fmt.Println(ok, m.Name, m.Text)
	// Output:
	// true Helper It shipped yesterday.
}
