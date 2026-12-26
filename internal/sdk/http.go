package sdk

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
	"strings"
	"time"

	api "github.com/AsterLabsHQ/aster-proto/common/v1"
	kratos "github.com/go-kratos/kratos/v3/transport/http"
	"google.golang.org/genproto/googleapis/api/httpbody"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Config struct {
	Transport http.RoundTripper
	Timeout   time.Duration
}
type Client struct{ cc *kratos.Client }
type Operation struct {
	RPC, Method, Path   string
	Status, Credentials int
	ContentType, Accept string
}
type HTTPError struct {
	Status int
	Header http.Header
	Detail *api.Error
	OAuth  *api.OAuthErrorPayload
}

func (e *HTTPError) Error() string { return fmt.Sprintf("aster: HTTP %d", e.Status) }

type call struct {
	op       Operation
	auth     int
	cookie   *http.Cookie
	csrf     string
	response *http.Header
	redirect string
}
type contextKey struct{}
type CallOption func(*call, *http.Request) error

func (c *call) authorize(allowed int) error {
	if c.auth != 0 || c.op.Credentials&allowed == 0 {
		return errors.New("unexpected or conflicting credential")
	}
	c.auth = allowed
	return nil
}
func Bearer(token string) CallOption {
	return func(c *call, r *http.Request) error {
		if token == "" {
			return errors.New("missing bearer token")
		}
		if err := c.authorize(4 | 8); err != nil {
			return err
		}
		r.Header.Set("Authorization", "Bearer "+token)
		return nil
	}
}
func Basic(id, secret string) CallOption {
	return func(c *call, r *http.Request) error {
		if id == "" || secret == "" || strings.Contains(id, ":") {
			return errors.New("invalid client credentials")
		}
		if err := c.authorize(16); err != nil {
			return err
		}
		r.SetBasicAuth(id, secret)
		return nil
	}
}

const (
	signInBrowser       = 32
	verificationBrowser = 2048
)

func Session(cookie *http.Cookie, csrf string) CallOption {
	return func(c *call, r *http.Request) error {
		if cookie == nil || cookie.Valid() != nil || cookie.Value == "" {
			return errors.New("invalid cookie")
		}
		bit := map[string]int{
			"__Host-ones_session":         2,
			"ones_session":                2,
			"__Host-ones_sign_in":         signInBrowser,
			"__Host-ones_account_session": 64,
			"__Host-ones_verify":          verificationBrowser,
			"ones_verify":                 verificationBrowser,
		}[cookie.Name]
		if err := c.authorize(bit); err != nil {
			return err
		}
		r.AddCookie(cookie)
		c.cookie, c.csrf = cookie, csrf
		return nil
	}
}
func ResponseHeader(dst *http.Header) CallOption {
	return func(c *call, _ *http.Request) error { c.response = dst; return nil }
}

// Kratos uses net/http's default redirect policy. Keep 3xx responses visible
// to the caller without replaying any credentials to another location.
type transport struct{ http.RoundTripper }

func (t transport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := t.RoundTripper.RoundTrip(req)
	if err == nil && res.StatusCode >= 300 && res.StatusCode < 400 {
		c := req.Context().Value(contextKey{}).(*call)
		c.redirect = res.Header.Get("Location")
		res.Header.Del("Location")
	}
	return res, err
}
func status(ctx context.Context, res *http.Response) error {
	c := ctx.Value(contextKey{}).(*call)
	if c.redirect != "" {
		res.Header.Set("Location", c.redirect)
	}
	if c.response != nil {
		*c.response = res.Header.Clone()
	}
	if res.StatusCode == c.op.Status {
		return nil
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	result := &HTTPError{Status: res.StatusCode, Header: res.Header.Clone()}
	if c.op.Credentials == 16 {
		var detail api.OAuthErrorPayload
		if decode(data, &detail) == nil {
			result.OAuth = &detail
		}
	} else {
		var detail api.Error
		if decode(data, &detail) == nil {
			result.Detail = &detail
		}
	}
	return result
}
func response(_ context.Context, res *http.Response, out any) error {
	if _, ok := out.(*emptypb.Empty); ok {
		return nil
	}
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if body, ok := out.(*httpbody.HttpBody); ok {
		body.Data, body.ContentType = data, res.Header.Get("Content-Type")
		return nil
	}
	return decode(data, out.(proto.Message))
}

func NewClient(endpoint string, cfg Config) (*Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("expected an HTTP(S) origin")
	}
	if cfg.Transport == nil {
		cfg.Transport = http.DefaultTransport
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	cc, err := kratos.NewClient(context.Background(), kratos.WithEndpoint(endpoint),
		kratos.WithTransport(transport{cfg.Transport}), kratos.WithTimeout(cfg.Timeout),
		kratos.WithRequestEncoder(func(_ context.Context, _ string, v any) ([]byte, error) { return v.([]byte), nil }),
		kratos.WithResponseDecoder(response), kratos.WithErrorDecoder(status))
	if err != nil {
		return nil, err
	}
	return &Client{cc}, nil
}
func (c *Client) Close() error { return c.cc.Close() }

func encode(media string, value any) ([]byte, string, error) {
	switch media {
	case "application/x-www-form-urlencoded":
		form := url.Values{}
		for k, v := range value.(map[string]any) {
			form.Set(k, fmt.Sprint(v))
		}
		return []byte(form.Encode()), media, nil
	case "multipart/form-data":
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		fields := value.(map[string]any)
		for k, v := range fields {
			if k != "file" {
				if err := w.WriteField(k, fmt.Sprint(v)); err != nil {
					return nil, "", err
				}
			}
		}
		ext := "xlsx"
		if fields["format"] == "csv" {
			ext = "csv"
		}
		part, err := w.CreateFormFile("file", "import."+ext)
		if err != nil {
			return nil, "", err
		}
		if _, err = part.Write(fields["file"].([]byte)); err != nil {
			return nil, "", err
		}
		if err = w.Close(); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), w.FormDataContentType(), nil
	default:
		data, err := json.Marshal(value)
		return data, media, err
	}
}

func (c *Client) Invoke(ctx context.Context, op Operation, in, out proto.Message, opts ...CallOption) error {
	call := &call{op: op}
	req := http.Request{Header: http.Header{}}
	for _, opt := range opts {
		if err := opt(call, &req); err != nil {
			return err
		}
	}
	if call.auth == 0 && op.Credentials&(1|128|256) == 0 {
		return errors.New("missing credential")
	}
	path, media := op.Path, op.ContentType
	query := url.Values{}
	var body any
	m := in.ProtoReflect()
	fields := m.Descriptor().Fields()
	p := projection{}
	for i := 0; i < fields.Len(); i++ {
		f := fields.Get(i)
		if !m.Has(f) {
			continue
		}
		name := f.JSONName()
		value := p.field(f, m.Get(f), name, 0)
		if err := errors.Join(p.failures...); err != nil {
			return err
		}
		if f.Name() == "body" {
			data, mt, err := encode(media, value)
			if err != nil {
				return err
			}
			body, media = data, mt
			continue
		}
		switch member(f).GetParameter().GetLocation() {
		case api.Parameter_HEADER:
			req.Header.Set(name, fmt.Sprint(value))
		case api.Parameter_PATH:
			s := fmt.Sprint(value)
			if s == "" || s == "." || s == ".." {
				return fmt.Errorf("invalid path parameter %s", name)
			}
			path = strings.ReplaceAll(path, "{"+string(f.Name())+"}", url.PathEscape(s))
		case api.Parameter_QUERY:
			if items, ok := value.([]any); ok {
				for _, item := range items {
					query.Add(name, fmt.Sprint(item))
				}
			} else {
				query.Set(name, fmt.Sprint(value))
			}
		}
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	// Sign-in tickets and verification codes bind a browser before a session exists.
	if call.cookie != nil && call.auth != signInBrowser && call.auth != verificationBrowser && op.Method != "GET" {
		if call.csrf != "" {
			req.Header.Set("X-CSRF-Token", call.csrf)
		}
		if req.Header.Get("X-CSRF-Token") == "" {
			return errors.New("cookie mutation requires CSRF token")
		}
	}
	return c.cc.Invoke(context.WithValue(ctx, contextKey{}, call), op.Method, path, body, out,
		kratos.Header(&req.Header), kratos.ContentType(media), kratos.Accept(op.Accept),
		kratos.Operation(op.RPC), kratos.PathTemplate(op.Path))
}
