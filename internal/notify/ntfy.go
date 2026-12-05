package notify

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strings"
)

// Ntfy posts push notifications to an ntfy.sh topic. Anyone who knows the
// topic name can read it, so treat the name like a password (keep it in a
// secret) and make it long and random.
type Ntfy struct {
	Server string // defaults to https://ntfy.sh
	Topic  string
	HTTP   *http.Client
}

// Push sends one notification. click is opened when it is tapped.
func (n Ntfy) Push(ctx context.Context, title, body, click string) error {
	if n.Topic == "" {
		return errors.New("ntfy not configured (need NTFY_TOPIC)")
	}
	server := n.Server
	if server == "" {
		server = "https://ntfy.sh"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(server, "/")+"/"+n.Topic, strings.NewReader(body))
	if err != nil {
		return err
	}
	// Header values must be ASCII-safe; ntfy decodes RFC 2047 titles.
	req.Header.Set("Title", mime.BEncoding.Encode("utf-8", title))
	req.Header.Set("Tags", "film_projector")
	if click != "" {
		req.Header.Set("Click", click)
	}
	resp, err := n.HTTP.Do(req)
	if err != nil {
		// The URL contains the topic, which is secret: don't log it.
		return errors.New("ntfy request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("ntfy: %s", resp.Status)
	}
	return nil
}
