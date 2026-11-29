package catalogue

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"
)

// Image contract labels (Arch §6 C5) read for metadata detection (C3).
const (
	LabelDescription    = "airlock.description"
	LabelTools          = "airlock.tools"
	LabelVersion        = "airlock.version"
	LabelGroup          = "airlock.group"
	LabelOCIDescription = "org.opencontainers.image.description"
	LabelOCIVersion     = "org.opencontainers.image.version"
	LabelOCISource      = "org.opencontainers.image.source"
	LabelOCIDocs        = "org.opencontainers.image.documentation"
)

// contractLabels are the labels kept per tag (everything else in the config blob is dropped).
var contractLabels = []string{LabelDescription, LabelTools, LabelVersion, LabelGroup, "airlock.image", "airlock.root",
	LabelOCIDescription, LabelOCIVersion, LabelOCISource, LabelOCIDocs}

// Metadata fields that can be detected or overridden.
const (
	FieldDescription = "description"
	FieldTools       = "tools"
	FieldVersion     = "version"
	FieldSourceURL   = "source_url"
	FieldDocsURL     = "docs_url"
	FieldGroup       = "group"
)

// Fields lists the metadata fields in display order.
var Fields = []string{FieldDescription, FieldTools, FieldVersion, FieldSourceURL, FieldDocsURL, FieldGroup}

// Limits for metadata values (labels are untrusted input).
const (
	MaxDescription = 500
	MaxTool        = 64
	MaxTools       = 50
	MaxURL         = 500
	MaxVersion     = 128
	MaxGroup       = 64
)

// Metadata is an image's descriptive data.
type Metadata struct {
	Description string   `json:"description"`
	Tools       []string `json:"tools"`
	Version     string   `json:"version"`
	SourceURL   string   `json:"source_url"`
	DocsURL     string   `json:"docs_url"`
	Group       string   `json:"group"`
}

// Detected is metadata read from labels plus the label each field came from.
type Detected struct {
	Metadata
	Labels map[string]string `json:"labels"` // field -> label name used
}

// ContractLabels returns the contract labels of a config blob's label set (bounded values).
func ContractLabels(labels map[string]string) map[string]string {
	out := map[string]string{}
	for _, k := range contractLabels {
		if v, ok := labels[k]; ok {
			out[k] = clip(v, 2000)
		}
	}
	return out
}

// Detect reads metadata from image labels (C3 precedence): description from airlock.description, else the OCI
// description; tools from airlock.tools; version from airlock.version, else the OCI version; source and docs links
// from the OCI labels; group from airlock.group.
func Detect(labels map[string]string) Detected {
	d := Detected{Labels: map[string]string{}}
	first := func(field string, keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(labels[k]); v != "" {
				d.Labels[field] = k
				return v
			}
		}
		return ""
	}
	d.Description = clip(first(FieldDescription, LabelDescription, LabelOCIDescription), MaxDescription)
	if v := first(FieldTools, LabelTools); v != "" {
		d.Tools = ParseTools(v)
	}
	if d.Tools == nil {
		d.Tools = []string{}
		delete(d.Labels, FieldTools)
	}
	d.Version = clip(first(FieldVersion, LabelVersion, LabelOCIVersion), MaxVersion)
	d.SourceURL = CleanURL(first(FieldSourceURL, LabelOCISource))
	if d.SourceURL == "" {
		delete(d.Labels, FieldSourceURL)
	}
	d.DocsURL = CleanURL(first(FieldDocsURL, LabelOCIDocs))
	if d.DocsURL == "" {
		delete(d.Labels, FieldDocsURL)
	}
	d.Group = clip(first(FieldGroup, LabelGroup), MaxGroup)
	return d
}

// Count returns how many fields were detected.
func (d Detected) Count() int { return len(d.Labels) }

// ParseTools splits airlock.tools: a JSON array when the value starts with "[" (decision D5), else comma-separated.
// Empty and duplicate entries are dropped; at most MaxTools entries of MaxTool characters.
func ParseTools(s string) []string {
	s = strings.TrimSpace(s)
	var parts []string
	if strings.HasPrefix(s, "[") {
		if json.Unmarshal([]byte(s), &parts) != nil {
			parts = nil
		}
	} else {
		parts = strings.Split(s, ",")
	}
	out := []string{}
	for _, p := range parts {
		p = clip(strings.TrimSpace(p), MaxTool)
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
		if len(out) == MaxTools {
			break
		}
	}
	return out
}

// CleanURL returns s when it is an absolute http(s) URL of bounded length, else "".
func CleanURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > MaxURL {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	return s
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// Overrides are the fields an admin (or the config file) set by hand. A set field sticks when later tags bring
// different labels.
type Overrides struct {
	Description *string   `json:"description,omitempty"`
	Tools       *[]string `json:"tools,omitempty"`
	Version     *string   `json:"version,omitempty"`
	SourceURL   *string   `json:"source_url,omitempty"`
	DocsURL     *string   `json:"docs_url,omitempty"`
	Group       *string   `json:"group,omitempty"`
}

// Fields returns the overridden field names.
func (o Overrides) Fields() []string {
	out := []string{}
	for _, f := range Fields {
		if o.has(f) {
			out = append(out, f)
		}
	}
	return out
}

func (o Overrides) has(f string) bool {
	switch f {
	case FieldDescription:
		return o.Description != nil
	case FieldTools:
		return o.Tools != nil
	case FieldVersion:
		return o.Version != nil
	case FieldSourceURL:
		return o.SourceURL != nil
	case FieldDocsURL:
		return o.DocsURL != nil
	case FieldGroup:
		return o.Group != nil
	}
	return false
}

// Effective is the metadata shown to users: each overridden field, else the detected value.
func Effective(d Metadata, o Overrides) Metadata {
	e := d
	if o.Description != nil {
		e.Description = *o.Description
	}
	if o.Tools != nil {
		e.Tools = *o.Tools
	}
	if o.Version != nil {
		e.Version = *o.Version
	}
	if o.SourceURL != nil {
		e.SourceURL = *o.SourceURL
	}
	if o.DocsURL != nil {
		e.DocsURL = *o.DocsURL
	}
	if o.Group != nil {
		e.Group = *o.Group
	}
	if e.Tools == nil {
		e.Tools = []string{}
	}
	return e
}

// MetadataSource classifies an image for the admin table: labels (all from labels), overridden (some fields set
// by hand, something detected) or manual (nothing detected).
func MetadataSource(d Detected, o Overrides) string {
	switch {
	case d.Count() == 0:
		return "manual"
	case len(o.Fields()) > 0:
		return "overridden"
	}
	return "labels"
}

// BuildOverrides turns the values an admin saved into overrides: a field is overridden when the admin asked for it
// (overridden) or when nothing was detected for it and the admin entered a value (manual entry).
func BuildOverrides(in Metadata, overridden []string, d Detected) Overrides {
	var o Overrides
	want := func(f string, empty bool) bool {
		if slices.Contains(overridden, f) {
			return true
		}
		_, det := d.Labels[f]
		return !det && !empty
	}
	if want(FieldDescription, in.Description == "") {
		v := in.Description
		o.Description = &v
	}
	if want(FieldTools, len(in.Tools) == 0) {
		v := slices.Clone(in.Tools)
		if v == nil {
			v = []string{}
		}
		o.Tools = &v
	}
	if want(FieldVersion, in.Version == "") {
		v := in.Version
		o.Version = &v
	}
	if want(FieldSourceURL, in.SourceURL == "") {
		v := in.SourceURL
		o.SourceURL = &v
	}
	if want(FieldDocsURL, in.DocsURL == "") {
		v := in.DocsURL
		o.DocsURL = &v
	}
	if want(FieldGroup, in.Group == "") {
		v := in.Group
		o.Group = &v
	}
	return o
}
