// Package mcp is a small Model Context Protocol server: JSON-RPC 2.0 over
// newline-delimited messages (MCP's stdio transport), offering tools only.
// The app serves it on a unix socket of the user's own; `bowel mcp` bridges
// an agent's stdio to that socket (Bridge), so agents register it as an
// ordinary stdio server. Agents elsewhere reach it over HTTP (http.go).
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
)

// Versions are the protocol versions the server speaks, newest first.
var Versions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// Tool is one tool the server offers.
type Tool struct {
	Name        string
	Title       string
	Description string
	// Input is the JSON Schema of the arguments; nil takes none.
	Input map[string]any
	// ReadOnly tools change nothing; Destructive ones may undo what the
	// user set up. Both are hints for the agent's own prompts.
	ReadOnly    bool
	Destructive bool
	// Run does the call. args is the arguments object ("{}" when none).
	// An error is reported to the agent as the tool's failure, in words.
	Run func(ctx context.Context, s *Session, args json.RawMessage) (any, error)
}

// Server answers MCP requests with its tools.
type Server struct {
	Name, Title, Version string
	// Instructions tell the agent what the server is for.
	Instructions string
	Tools        []Tool
	// OnInit, when set, sees each session's initialize request (its
	// params) before it is answered: the place to note who is calling.
	OnInit func(s *Session, params json.RawMessage)
}

// Session is one agent's connection.
type Session struct {
	mu sync.Mutex
	// client is the agent's name and version, as it said in initialize.
	client string
	vals   map[string]any
}

// Get is a value the app keeps for the session, as an approval it gave.
func (s *Session) Get(key string) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vals[key]
}

// Set keeps a value for the rest of the session.
func (s *Session) Set(key string, v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vals == nil {
		s.vals = map[string]any{}
	}
	s.vals[key] = v
}

// Name is the client's name for people: "an agent" when it gave none.
func (s *Session) Name() string {
	if s == nil {
		return "agent"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client == "" {
		return "agent"
	}
	return s.client
}

// JSON-RPC error codes.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeNoMethod       = -32601
	codeInvalidParams  = -32602
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// maxMessage bounds one message; tools take small arguments.
const maxMessage = 4 << 20

// Serve answers the messages read from r on w until r ends or ctx is done.
// Each request runs on its own goroutine, so that one waiting for the
// user's approval does not hold up pings or the agent's cancellations.
func (srv *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	c := srv.conn()
	var (
		wmu      sync.Mutex
		inflight sync.WaitGroup
	)
	// When the agent's input ends, what it asked is still answered: a
	// client may close its side and read on.
	defer cancel()
	defer inflight.Wait()
	send := func(resp *response) {
		b := encode(resp)
		wmu.Lock()
		defer wmu.Unlock()
		_, _ = w.Write(append(b, '\n'))
	}
	go func() { // a reader blocked on a connection ends with it
		<-ctx.Done()
		if c, ok := r.(io.Closer); ok {
			_ = c.Close()
		}
	}()
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := readLine(br)
		if len(line) > 0 {
			req, call, reply := c.message(line)
			if reply != nil {
				send(reply)
			}
			if call {
				// Known before the next message is read, so that a
				// cancellation sent right behind it finds it.
				run := c.start(ctx, req)
				inflight.Add(1)
				go func() {
					defer inflight.Done()
					if resp := run(); resp != nil {
						send(resp)
					}
				}()
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) || ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
}

// conn is one agent's connection, whatever carries it (a stream, or HTTP
// requests): its session, and the requests in flight it may cancel.
type conn struct {
	srv     *Server
	sess    *Session
	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func (srv *Server) conn() *conn {
	return &conn{srv: srv, sess: &Session{}, cancels: map[string]context.CancelFunc{}}
}

// message reads one message. reply is an answer due at once (the message
// was not JSON, or not a request); call says req is a request to answer.
// A notification is done with here: a cancellation ends what it names.
func (c *conn) message(line []byte) (req request, call bool, reply *response) {
	switch {
	case json.Unmarshal(line, &req) != nil:
		return req, false, &response{ID: json.RawMessage("null"), Error: &rpcError{Code: codeParse, Message: "parse error"}}
	case req.JSONRPC != "2.0" || req.Method == "":
		if len(req.ID) > 0 { // a response to us, or nonsense: we send no requests
			return req, false, &response{ID: req.ID, Error: &rpcError{Code: codeInvalidRequest, Message: "invalid request"}}
		}
		return req, false, nil
	case len(req.ID) == 0 || string(req.ID) == "null":
		if req.Method == "notifications/cancelled" {
			var p struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			if json.Unmarshal(req.Params, &p) == nil {
				c.mu.Lock()
				if cancel := c.cancels[string(p.RequestID)]; cancel != nil {
					cancel()
				}
				c.mu.Unlock()
			}
		}
		// Other notifications (initialized, …) need nothing.
		return req, false, nil
	}
	return req, true, nil
}

// answer runs the request req: nil when it was cancelled before it ended,
// as a cancelled request gets no answer.
func (c *conn) answer(ctx context.Context, req request) *response { return c.start(ctx, req)() }

// start makes req one that a cancellation can name, from now on, and
// returns what runs it and answers as answer does. A stream reads on while
// its requests run; one started before the next read is there for a
// cancellation sent right behind it.
func (c *conn) start(ctx context.Context, req request) func() *response {
	rctx, rcancel := context.WithCancel(ctx)
	key := string(req.ID)
	c.mu.Lock()
	c.cancels[key] = rcancel
	c.mu.Unlock()
	return func() *response {
		res, rerr := c.srv.handle(rctx, c.sess, req)
		cancelled := rctx.Err() != nil // the agent gave up on it, or left
		c.mu.Lock()
		delete(c.cancels, key)
		c.mu.Unlock()
		rcancel()
		if cancelled {
			return nil
		}
		return &response{ID: req.ID, Result: res, Error: rerr}
	}
}

// encode is resp as it is sent.
func encode(resp *response) []byte {
	resp.JSONRPC = "2.0"
	b, err := json.Marshal(resp)
	if err != nil {
		b, _ = json.Marshal(response{JSONRPC: "2.0", ID: resp.ID, Error: &rpcError{Code: -32603, Message: err.Error()}})
	}
	return b
}

// readLine is the next message: a line, without its end.
func readLine(br *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		chunk, isPrefix, err := br.ReadLine()
		line = append(line, chunk...)
		if len(line) > maxMessage {
			return nil, fmt.Errorf("mcp: a message over %d bytes", maxMessage)
		}
		if err != nil || !isPrefix {
			return line, err
		}
	}
}

func (srv *Server) handle(ctx context.Context, sess *Session, req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name    string `json:"name"`
				Title   string `json:"title"`
				Version string `json:"version"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(req.Params, &p)
		name := p.ClientInfo.Title
		if name == "" {
			name = p.ClientInfo.Name
		}
		if name != "" && p.ClientInfo.Version != "" {
			name += " " + p.ClientInfo.Version
		}
		if name != "" {
			sess.mu.Lock()
			sess.client = name
			sess.mu.Unlock()
		}
		if srv.OnInit != nil {
			srv.OnInit(sess, req.Params)
		}
		v := Versions[0]
		if slices.Contains(Versions, p.ProtocolVersion) {
			v = p.ProtocolVersion
		}
		info := map[string]any{"name": srv.Name, "version": srv.Version}
		if srv.Title != "" {
			info["title"] = srv.Title
		}
		res := map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      info,
		}
		if srv.Instructions != "" {
			res["instructions"] = srv.Instructions
		}
		return res, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		tools := make([]map[string]any, 0, len(srv.Tools))
		for _, t := range srv.Tools {
			in := t.Input
			if in == nil {
				in = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			m := map[string]any{"name": t.Name, "description": t.Description, "inputSchema": in,
				"annotations": map[string]any{"readOnlyHint": t.ReadOnly, "destructiveHint": t.Destructive, "openWorldHint": false}}
			if t.Title != "" {
				m["title"] = t.Title
				m["annotations"].(map[string]any)["title"] = t.Title
			}
			tools = append(tools, m)
		}
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{Code: codeInvalidParams, Message: err.Error()}
		}
		i := slices.IndexFunc(srv.Tools, func(t Tool) bool { return t.Name == p.Name })
		if i < 0 {
			return nil, &rpcError{Code: codeInvalidParams, Message: "unknown tool: " + p.Name}
		}
		args := p.Arguments
		if len(args) == 0 || string(args) == "null" {
			args = json.RawMessage("{}")
		}
		out, err := run(ctx, srv.Tools[i], sess, args)
		if err != nil {
			return map[string]any{"content": []any{text(err.Error())}, "isError": true}, nil
		}
		return Result(out), nil
	}
	return nil, &rpcError{Code: codeNoMethod, Message: "method not found: " + req.Method}
}

// run calls t, turning a panic into the tool's failure.
func run(ctx context.Context, t Tool, sess *Session, args json.RawMessage) (out any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("internal error: %v", r)
		}
	}()
	return t.Run(ctx, sess, args)
}

// Pictures is a tool's output with images after it: Value is returned as
// any output is, then each image as an image of its own.
type Pictures struct {
	Value  any
	Images []Image
}

// Image is an image a tool returns.
type Image struct {
	MIME string
	Data []byte
}

func text(s string) map[string]any { return map[string]any{"type": "text", "text": s} }

// Result is a tool's output as MCP returns it: a string as text; Pictures as
// its value and its images; anything
// else as indented JSON, and, when it is an object, as structured content
// too.
func Result(out any) map[string]any {
	if p, ok := out.(Pictures); ok {
		res := Result(p.Value)
		content := res["content"].([]any)
		for _, img := range p.Images {
			// JSON writes bytes as base64, as MCP has them.
			content = append(content, map[string]any{"type": "image", "mimeType": img.MIME, "data": img.Data})
		}
		res["content"] = content
		return res
	}
	if s, ok := out.(string); ok {
		return map[string]any{"content": []any{text(s)}}
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return map[string]any{"content": []any{text(err.Error())}, "isError": true}
	}
	res := map[string]any{"content": []any{text(string(b))}}
	if len(b) > 0 && b[0] == '{' {
		res["structuredContent"] = json.RawMessage(b)
	}
	return res
}

// Args decodes a tool's arguments into v, refusing names v does not have:
// an agent's typo should fail, not be ignored.
func Args(raw json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("bad arguments: %w", err)
	}
	return nil
}
