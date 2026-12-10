package isent

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"isent.dev/go/internal/flex"
)

// TemplateStatus is whether a template has a published version.
type TemplateStatus string

// The template statuses.
const (
	TemplateDraft     TemplateStatus = "draft"
	TemplatePublished TemplateStatus = "published"
)

// TemplateVariableType is the kind of value a template variable takes.
type TemplateVariableType string

// The template variable types.
const (
	VariableString TemplateVariableType = "string"
	VariableNumber TemplateVariableType = "number"
	VariableURL    TemplateVariableType = "url"
	VariableDate   TemplateVariableType = "date"
)

// TemplateEditor is how a template's content is made.
type TemplateEditor string

// The template editors.
const (
	// TemplateEditorVisual: built in the dashboard's visual editor, which renders html and text.
	TemplateEditorVisual TemplateEditor = "visual"
	// TemplateEditorHTML: html written by hand. Setting HTML through the API makes a template html.
	TemplateEditorHTML TemplateEditor = "html"
)

// TemplateVariable is a variable a template uses.
type TemplateVariable struct {
	// Key is the variable's name, as used in {{key}}.
	Key  string               `json:"key"`
	Type TemplateVariableType `json:"type"`
	// Fallback is used when a send leaves the variable out.
	Fallback *string `json:"fallback,omitempty"`
	// Required set to true makes a send fail unless it passes this variable (the fallback is not used); false makes
	// it optional, empty when neither a value nor a fallback is given. Left out (nil), the fallback is used, else the
	// send fails.
	Required *bool `json:"required,omitempty"`
}

// Template is a reusable email.
type Template struct {
	// Object is always "template".
	Object string `json:"object"`
	// ID starts with tmpl_.
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Alias   *string `json:"alias"`
	Subject string  `json:"subject"`
	// PreviewText is the preheader inbox lists show after the subject; sends add it to the top of the html,
	// hidden. Nil when there is none.
	PreviewText *string `json:"preview_text"`
	// Editor is how the content is made: visual (the dashboard's visual editor) or html (written by hand).
	Editor    TemplateEditor     `json:"editor"`
	From      *string            `json:"from"`
	ReplyTo   *string            `json:"reply_to"`
	HTML      string             `json:"html"`
	Text      *string            `json:"text"`
	Variables []TemplateVariable `json:"variables"`
	Status    TemplateStatus     `json:"status"`
	// PublishedVersion is nil until the template is published.
	PublishedVersion *int64    `json:"published_version"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// UnmarshalJSON accepts the published version as a number, a numeric string or null.
func (t *Template) UnmarshalJSON(b []byte) error {
	type plain Template
	aux := struct {
		*plain
		PublishedVersion flex.NullInt `json:"published_version"`
	}{plain: (*plain)(t)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	t.PublishedVersion = aux.PublishedVersion.P
	return nil
}

// CreateTemplateParams creates a draft template. Nil fields are left out; isent.String("") sends "" and an empty,
// non-nil Variables is sent as [].
type CreateTemplateParams struct {
	// Name is 1 to 120 characters.
	Name string `json:"name"`
	// Alias is a readable id to send with, such as "welcome": lowercase letters, digits and dashes.
	Alias string `json:"alias,omitempty"`
	// Subject is up to 998 characters.
	Subject *string `json:"subject,omitempty"`
	// PreviewText is the preheader inbox lists show after the subject, up to 500 characters; sends add it to the top
	// of the html, hidden.
	PreviewText *string            `json:"preview_text,omitempty"`
	From        *string            `json:"from,omitempty"`
	ReplyTo     *string            `json:"reply_to,omitempty"`
	HTML        *string            `json:"html,omitempty"`
	Text        *string            `json:"text,omitempty"`
	Variables   []TemplateVariable `json:"variables,omitzero"`
}

// UpdateTemplateParams changes a template's draft. Fields left zero (nil) are not changed; Null clears a nullable
// field (PreviewText: isent.Null[string]() removes the preview text). Subject and HTML are pointers so an empty
// string can be sent: HTML: isent.String("") with Text set makes a text-only template. Setting HTML makes the
// template an html template (Editor html). Variables nil leaves the list as it is; an empty, non-nil slice
// ([]TemplateVariable{}) clears it.
type UpdateTemplateParams struct {
	Name    string           `json:"name,omitempty"`
	Alias   Nullable[string] `json:"alias,omitzero"`
	Subject *string          `json:"subject,omitempty"`
	// PreviewText is the preheader, up to 500 characters.
	PreviewText Nullable[string]   `json:"preview_text,omitzero"`
	From        Nullable[string]   `json:"from,omitzero"`
	ReplyTo     Nullable[string]   `json:"reply_to,omitzero"`
	HTML        *string            `json:"html,omitempty"`
	Text        Nullable[string]   `json:"text,omitzero"`
	Variables   []TemplateVariable `json:"variables,omitzero"`
}

// TemplatesService manages templates.
type TemplatesService struct{ client *Client }

// List returns every template.
//
// GET /templates
func (s *TemplatesService) List(ctx context.Context, opts ...RequestOption) (*List[Template], error) {
	return call[List[Template]](ctx, s.c(), operation{method: http.MethodGet, path: "/templates"}, opts)
}

// Create creates a draft template.
//
// POST /templates
func (s *TemplatesService) Create(ctx context.Context, params CreateTemplateParams, opts ...RequestOption) (*Template, error) {
	return call[Template](ctx, s.c(), operation{method: http.MethodPost, path: "/templates", body: params}, opts)
}

// Get returns a template by id or alias.
//
// GET /templates/{id}
func (s *TemplatesService) Get(ctx context.Context, idOrAlias string, opts ...RequestOption) (*Template, error) {
	return call[Template](ctx, s.c(), operation{method: http.MethodGet, path: pathf("/templates/%s", idOrAlias)}, opts)
}

// Update changes a template's draft, by id or alias; the published version is unchanged until you publish. Setting
// HTML makes the template an html template (Editor html).
//
// PATCH /templates/{id}
func (s *TemplatesService) Update(ctx context.Context, idOrAlias string, params UpdateTemplateParams, opts ...RequestOption) (*Template, error) {
	return call[Template](ctx, s.c(), operation{method: http.MethodPatch, path: pathf("/templates/%s", idOrAlias), body: params}, opts)
}

// Delete deletes a template, by id or alias.
//
// DELETE /templates/{id}
func (s *TemplatesService) Delete(ctx context.Context, idOrAlias string, opts ...RequestOption) (*DeletedObject, error) {
	return call[DeletedObject](ctx, s.c(), operation{method: http.MethodDelete, path: pathf("/templates/%s", idOrAlias)}, opts)
}

// Publish publishes the draft: sends with the template use it from now on.
//
// POST /templates/{id}/publish
func (s *TemplatesService) Publish(ctx context.Context, idOrAlias string, opts ...RequestOption) (*Template, error) {
	return call[Template](ctx, s.c(), operation{method: http.MethodPost, path: pathf("/templates/%s/publish", idOrAlias)}, opts)
}
