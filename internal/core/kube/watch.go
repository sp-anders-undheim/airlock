package kube

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// Event is one watch event (ADDED, MODIFIED, DELETED). Bookmarks are handled inside Watch.
type Event struct {
	Type   string
	Object json.RawMessage
}

type objectMeta struct {
	Metadata struct {
		ResourceVersion string `json:"resourceVersion"`
	} `json:"metadata"`
}

// Watch streams events of a collection (path like /api/v1/namespaces/ns/pods) from resourceVersion rv, with
// bookmarks, until the server ends the stream, fn returns an error or ctx is done. It returns the last seen
// resourceVersion so the caller can resume. An expired resourceVersion comes back as an error with IsGone(err):
// the caller lists again. Callers must not depend on a watch staying open (the reconciler polls as well).
func (c *Client) Watch(ctx context.Context, path string, query url.Values, rv string, timeoutSeconds int, fn func(Event) error) (string, error) {
	q := url.Values{}
	for k, v := range query {
		q[k] = v
	}
	q.Set("watch", "1")
	q.Set("allowWatchBookmarks", "true")
	if rv != "" {
		q.Set("resourceVersion", rv)
	}
	if timeoutSeconds > 0 {
		q.Set("timeoutSeconds", strconv.Itoa(timeoutSeconds))
	}
	req, err := c.request(ctx, http.MethodGet, path, q, nil, "")
	if err != nil {
		return rv, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return rv, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return rv, decodeStatus(http.MethodGet, path, resp)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		var ev struct {
			Type   string          `json:"type"`
			Object json.RawMessage `json:"object"`
		}
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			return rv, fmt.Errorf("watch %s: %w", path, err)
		}
		if ev.Type == "ERROR" {
			var st struct {
				Code    int    `json:"code"`
				Reason  string `json:"reason"`
				Message string `json:"message"`
			}
			_ = json.Unmarshal(ev.Object, &st)
			return rv, &StatusError{Code: st.Code, Reason: st.Reason, Message: st.Message, Method: http.MethodGet, Path: path}
		}
		var m objectMeta
		if json.Unmarshal(ev.Object, &m) == nil && m.Metadata.ResourceVersion != "" {
			rv = m.Metadata.ResourceVersion
		}
		if ev.Type == "BOOKMARK" {
			continue
		}
		if err := fn(Event{Type: ev.Type, Object: ev.Object}); err != nil {
			return rv, err
		}
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		return rv, err
	}
	return rv, ctx.Err()
}
