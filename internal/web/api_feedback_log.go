package web

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"

	"hobstack/internal/redact"
)

// logTailLines: how many of the app log's last lines a bug report offers to include.
const logTailLines = 200

// logTailBytes: the most read from the end of the log to find those lines.
const logTailBytes = 256 << 10

// redactLogLine hides what must not leave the machine in a bug report (see redact.Line).
func redactLogLine(line, home string) string { return redact.Line(line, home) }

// logTail: the last n lines of data (the end of a log file, maybe cut in the middle of a line), redacted.
// cut = data does not start at the beginning of the file, so its first line is partial and is dropped.
func logTail(data []byte, cut bool, n int, home string) []string {
	if cut {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		} else {
			data = nil
		}
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return []string{}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	for i, l := range lines {
		lines[i] = redactLogLine(l, home)
	}
	return lines
}

func (s *Server) appLogPath() string {
	if s.app == nil {
		return ""
	}
	return s.app.logFile
}

// getFeedbackLog: GET /api/feedback/log {path, lines}: the app log's last lines, redacted, for a bug report.
// path is shown with ~ for the home folder; lines is empty when there is no log yet.
func (s *Server) getFeedbackLog(w http.ResponseWriter, r *http.Request) {
	path := s.appLogPath()
	if path == "" {
		writeErr(w, http.StatusServiceUnavailable, "the log is not available")
		return
	}
	home := s.app.home
	lines := []string{}
	if f, err := os.Open(path); err == nil {
		defer f.Close()
		var cut bool
		if info, err := f.Stat(); err == nil && info.Size() > logTailBytes {
			f.Seek(info.Size()-logTailBytes, io.SeekStart)
			cut = true
		}
		data, err := io.ReadAll(io.LimitReader(f, logTailBytes))
		if err != nil {
			fail(w, err)
			return
		}
		lines = logTail(data, cut, logTailLines, home)
	} else if !errors.Is(err, os.ErrNotExist) {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": redactLogLine(path, home), "lines": lines})
}

// revealFeedbackLog: POST /api/feedback/log/reveal: shows the log file in Finder / Explorer, so the user can
// drag the whole file into the GitHub issue.
func (s *Server) revealFeedbackLog(w http.ResponseWriter, r *http.Request) {
	path := s.appLogPath()
	if path == "" || s.opener == nil {
		writeErr(w, http.StatusServiceUnavailable, "not available")
		return
	}
	if _, err := os.Stat(path); err != nil {
		writeErr(w, http.StatusNotFound, "there is no log file yet")
		return
	}
	if err := s.opener.Reveal(path); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
