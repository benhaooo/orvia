package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Output is what a command printed and how it ended.
type Output struct {
	Stdout   string
	Stderr   string
	ExitCode int
	// TimedOut: the command was killed for running too long.
	TimedOut bool
}

// Run runs a shell command (bash -lc) in dir and waits for it, at most timeout. onOutput, if set, receives output
// as it arrives.
func (s *Sandbox) Run(ctx context.Context, command, dir string, timeout time.Duration, onOutput func(stdout, stderr string)) (Output, error) {
	secs := max(int(timeout.Seconds()), 1)
	// coreutils timeout ends the whole command tree, so nothing keeps running after we stop waiting.
	wrapped := fmt.Sprintf("timeout -k 5 %d bash -lc %s", secs, shellQuote(command))
	msg, _ := json.Marshal(map[string]any{"process": map[string]any{
		"cmd": "/bin/bash", "args": []string{"-c", wrapped}, "envs": map[string]string{}, "cwd": dir,
	}})
	var body bytes.Buffer
	writeEnvelope(&body, 0, msg)

	rctx, cancel := context.WithTimeout(ctx, timeout+30*time.Second)
	defer cancel()
	started := time.Now()
	req, err := s.envd(rctx, http.MethodPost, "/process.Process/Start", &body)
	if err != nil {
		return Output{}, err
	}
	req.Header.Set("Content-Type", "application/connect+json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("Keepalive-Ping-Interval", "30")
	res, err := s.do(req)
	if err != nil {
		return Output{}, err
	}
	defer res.Body.Close()

	var out Output
	var stdout, stderr capped
	ended := false
	err = readEnvelopes(res.Body, func(flags byte, data []byte) error {
		if flags&0x02 != 0 {
			var end struct {
				Error *struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			_ = json.Unmarshal(data, &end)
			if end.Error != nil {
				return fmt.Errorf("sandbox: %s %s", end.Error.Code, end.Error.Message)
			}
			return io.EOF
		}
		var ev struct {
			Event struct {
				Data *struct {
					Stdout string `json:"stdout"`
					Stderr string `json:"stderr"`
				} `json:"data"`
				End *struct {
					ExitCode int    `json:"exitCode"`
					Status   string `json:"status"`
					Error    string `json:"error"`
				} `json:"end"`
			} `json:"event"`
		}
		if err := json.Unmarshal(data, &ev); err != nil {
			return nil
		}
		if d := ev.Event.Data; d != nil {
			o, _ := base64.StdEncoding.DecodeString(d.Stdout)
			e, _ := base64.StdEncoding.DecodeString(d.Stderr)
			stdout.Write(o)
			stderr.Write(e)
			if onOutput != nil && (len(o) > 0 || len(e) > 0) {
				onOutput(string(o), string(e))
			}
		}
		if e := ev.Event.End; e != nil {
			ended = true
			out.ExitCode = e.ExitCode
			if e.ExitCode == 0 && e.Status != "" && !strings.HasSuffix(e.Status, " 0") {
				if n, ok := exitStatus(e.Status); ok {
					out.ExitCode = n
				}
			}
		}
		return nil
	})
	out.Stdout, out.Stderr = stdout.String(), stderr.String()
	if err != nil && !errors.Is(err, io.EOF) {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		return out, err
	}
	if !ended {
		return out, errors.New("sandbox: the command's output ended early")
	}
	// timeout(1) exits 124 when it had to stop the command (137 when it then needed SIGKILL); 137 alone is also how
	// a process killed for memory ends, so it only counts when the command ran about as long as it was allowed.
	out.TimedOut = out.ExitCode == 124 || (out.ExitCode == 137 && timeout > 0 && time.Since(started) >= timeout-2*time.Second)
	return out, nil
}

// maxKept is how much of a command's stdout (and of its stderr) is kept: the start and the end, each half of it.
// A command that prints without end must not fill the server's memory; the model sees a clipped output anyway.
const maxKept = 1 << 20

// capped keeps the first and the last maxKept/2 bytes written to it.
type capped struct {
	head    []byte
	tail    []byte
	dropped int
}

func (c *capped) Write(p []byte) {
	if room := maxKept/2 - len(c.head); room > 0 {
		n := min(room, len(p))
		c.head = append(c.head, p[:n]...)
		p = p[n:]
	}
	if len(p) == 0 {
		return
	}
	c.tail = append(c.tail, p...)
	if over := len(c.tail) - maxKept/2; over > 0 {
		c.dropped += over
		c.tail = append(c.tail[:0], c.tail[over:]...)
	}
}

func (c *capped) String() string {
	if c.dropped == 0 {
		return string(c.head) + string(c.tail)
	}
	return fmt.Sprintf("%s\n…（中间省略了 %d 字节输出）…\n%s", c.head, c.dropped, c.tail)
}

// exitStatus reads "exit status N" or "signal: killed".
func exitStatus(s string) (int, bool) {
	if strings.HasPrefix(s, "exit status ") {
		n, err := strconv.Atoi(strings.TrimPrefix(s, "exit status "))
		return n, err == nil
	}
	if strings.HasPrefix(s, "signal: ") {
		return 137, true
	}
	return 0, false
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// writeEnvelope frames one Connect streaming message: flags byte, big-endian length, payload.
func writeEnvelope(w io.Writer, flags byte, data []byte) {
	var h [5]byte
	h[0] = flags
	binary.BigEndian.PutUint32(h[1:], uint32(len(data)))
	w.Write(h[:])
	w.Write(data)
}

func readEnvelopes(r io.Reader, fn func(flags byte, data []byte) error) error {
	br := bufio.NewReader(r)
	var h [5]byte
	for {
		if _, err := io.ReadFull(br, h[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		n := binary.BigEndian.Uint32(h[1:])
		if n > 32<<20 {
			return errors.New("sandbox: message too large")
		}
		data := make([]byte, n)
		if _, err := io.ReadFull(br, data); err != nil {
			return err
		}
		if err := fn(h[0], data); err != nil {
			return err
		}
	}
}

// Entry is one file or directory.
type Entry struct {
	Name     string
	Path     string
	Dir      bool
	Size     int64
	Modified time.Time
}

// List lists dir, depth levels deep (1 = its direct children).
func (s *Sandbox) List(ctx context.Context, dir string, depth int) ([]Entry, error) {
	var res struct {
		Entries []struct {
			Name         string          `json:"name"`
			Type         string          `json:"type"`
			Path         string          `json:"path"`
			Size         json.RawMessage `json:"size"`
			ModifiedTime time.Time       `json:"modifiedTime"`
		} `json:"entries"`
	}
	if err := s.unary(ctx, "/filesystem.Filesystem/ListDir", map[string]any{"path": dir, "depth": depth}, &res); err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(res.Entries))
	for _, e := range res.Entries {
		size, _ := strconv.ParseInt(strings.Trim(string(e.Size), `"`), 10, 64)
		out = append(out, Entry{Name: e.Name, Path: e.Path, Dir: e.Type == "FILE_TYPE_DIRECTORY", Size: size, Modified: e.ModifiedTime})
	}
	return out, nil
}

// MakeDir creates a directory and its parents.
func (s *Sandbox) MakeDir(ctx context.Context, dir string) error {
	err := s.unary(ctx, "/filesystem.Filesystem/MakeDir", map[string]any{"path": dir}, nil)
	var ce *connectError
	if errors.As(err, &ce) && ce.Code == "already_exists" {
		return nil
	}
	return err
}

type connectError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *connectError) Error() string { return "sandbox: " + e.Code + " " + e.Message }

func (s *Sandbox) unary(ctx context.Context, path string, in, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := s.envd(ctx, http.MethodPost, path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	res, err := s.c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("sandbox: %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("sandbox: %w", err)
	}
	if res.StatusCode == http.StatusBadGateway {
		return ErrGone
	}
	if res.StatusCode >= 300 {
		ce := &connectError{}
		if json.Unmarshal(body, ce) != nil || ce.Code == "" {
			return &envdError{status: res.StatusCode, msg: apiMessage(body)}
		}
		if ce.Code == "not_found" {
			return &envdError{status: http.StatusNotFound, msg: ce.Message}
		}
		return ce
	}
	if out != nil {
		return json.Unmarshal(body, out)
	}
	return nil
}

// ReadFile reads a whole file, at most limit bytes (an error if it is larger).
func (s *Sandbox) ReadFile(ctx context.Context, path string, limit int64) ([]byte, error) {
	req, err := s.envd(ctx, http.MethodGet, "/files?"+url.Values{"path": {path}}.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := s.do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file is larger than %d MB", limit>>20)
	}
	return data, nil
}

// WriteFile writes a file, creating its directory.
func (s *Sandbox) WriteFile(ctx context.Context, path string, data []byte) error {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", path)
	if err != nil {
		return err
	}
	fw.Write(data)
	mw.Close()
	req, err := s.envd(ctx, http.MethodPost, "/files?"+url.Values{"path": {path}}.Encode(), &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := s.do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	return nil
}
