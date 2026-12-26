// Package telegram is a stdlib-only Bot API client. It covers exactly the
// endpoints rex needs: sendMessage, sendVoice, sendDocument, sendChatAction,
// getUpdates (long polling), getFile + file download.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const apiRoot = "https://api.telegram.org"

type Client struct {
	Token  string
	ChatID int64
	// ThreadID is the forum topic every send is addressed to. Zero means
	// the chat itself (a DM, an ordinary group, or a forum's General topic).
	ThreadID int64
	HTTP     *http.Client
}

func New(token string, chatID int64) *Client {
	return &Client{
		Token:  token,
		ChatID: chatID,
		HTTP:   &http.Client{Timeout: 0}, // per-call ctx handles timeouts
	}
}

// WithChat returns a copy of the client that posts to a different chat,
// sharing the same HTTP client. The thread binding is dropped: a topic id
// is only meaningful inside the chat it belongs to.
func (c *Client) WithChat(chatID int64) *Client {
	if chatID == 0 || chatID == c.ChatID {
		return c
	}
	cp := *c
	cp.ChatID = chatID
	cp.ThreadID = 0
	return &cp
}

// WithThread returns a copy of the client bound to a forum topic, sharing the
// same HTTP client. Passing 0 clears the binding.
func (c *Client) WithThread(threadID int64) *Client {
	if threadID == c.ThreadID {
		return c
	}
	cp := *c
	cp.ThreadID = threadID
	return &cp
}

// target fills in chat_id (plus message_thread_id when this client is bound
// to a forum topic) on an outgoing form payload.
func (c *Client) target(v url.Values) {
	v.Set("chat_id", c.strChatID())
	if c.ThreadID != 0 {
		v.Set("message_thread_id", strconv.FormatInt(c.ThreadID, 10))
	}
}

// targetFields is the multipart equivalent of target.
func (c *Client) targetFields() map[string]string {
	f := map[string]string{"chat_id": c.strChatID()}
	if c.ThreadID != 0 {
		f["message_thread_id"] = strconv.FormatInt(c.ThreadID, 10)
	}
	return f
}

func (c *Client) endpoint(method string) string {
	return fmt.Sprintf("%s/bot%s/%s", apiRoot, c.Token, method)
}

// fileURL returns the URL for downloading a file given its Telegram file_path.
func (c *Client) fileURL(filePath string) string {
	return fmt.Sprintf("%s/file/bot%s/%s", apiRoot, c.Token, filePath)
}

// redact strips the bot token from a transport error. net/http reports
// failures as a *url.Error carrying the full request URL, and Bot API URLs
// embed the token, so an unredacted error would put the secret in the logs.
// The error chain is preserved, so errors.Is / errors.As keep working.
func (c *Client) redact(err error) error {
	if err == nil || c.Token == "" {
		return err
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		ue.URL = strings.ReplaceAll(ue.URL, c.Token, "<redacted>")
	}
	if strings.Contains(err.Error(), c.Token) {
		// Not a *url.Error (or the token is somewhere else in the text):
		// fall back to a scrubbed message that still unwraps to the cause.
		return &redactedError{msg: strings.ReplaceAll(err.Error(), c.Token, "<redacted>"), cause: err}
	}
	return err
}

type redactedError struct {
	msg   string
	cause error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.cause }

type apiResponse struct {
	OK          bool            `json:"ok"`
	Description string          `json:"description,omitempty"`
	Result      json.RawMessage `json:"result,omitempty"`
}

func (c *Client) doJSON(ctx context.Context, method string, payload url.Values) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(method),
		bytes.NewBufferString(payload.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req)
}

func (c *Client) doMultipart(ctx context.Context, method string, fields map[string]string, files map[string]filePart) (json.RawMessage, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			return nil, err
		}
	}
	for k, fp := range files {
		fw, err := mw.CreateFormFile(k, fp.name)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write(fp.data); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(method), &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return c.do(req)
}

func (c *Client) do(req *http.Request) (json.RawMessage, error) {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, c.redact(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var r apiResponse
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("telegram: decode: %w: %s", err, data)
	}
	if !r.OK {
		return nil, fmt.Errorf("telegram: %s", r.Description)
	}
	return r.Result, nil
}

type filePart struct {
	name string
	data []byte
}

// strChatID formats ChatID for form encoding.
func (c *Client) strChatID() string { return strconv.FormatInt(c.ChatID, 10) }

// Download fetches a file by Telegram file_path and returns its bytes.
func (c *Client) Download(ctx context.Context, filePath string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.fileURL(filePath), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, c.redact(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("telegram file GET %s: %s", filePath, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// Timestamp is the type used by Update.Date. Declared here so other packages
// can use it without importing this whole file.
type Timestamp = int64
