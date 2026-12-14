package hooks

import (
	"sync"
	"time"

	"hobstack/internal/store"
)

// emitEvery: the live output of a run goes to the page at most 4 times per second;
// what arrives in between is sent together.
const emitEvery = 250 * time.Millisecond

// output collects a run's stdout / stderr: it keeps the tail for the run row and sends the new
// bytes to the page as throttled chunks. It is the io.Writer given to the command.
type output struct {
	send func(chunk string) // emits one SSE chunk; never called with mu held

	mu        sync.Mutex
	tail      []byte // the last bytes (at most 2 x MaxHookOutput; store trims to MaxHookOutput)
	pending   []byte // written but not yet sent
	scheduled bool   // a timer will send pending
	lastSent  time.Time

	sendMu sync.Mutex // keeps the chunks in order (timer vs. the final flush)
}

func newOutput(send func(string)) *output { return &output{send: send} }

// Write is called by the command's output copier.
func (o *output) Write(b []byte) (int, error) {
	o.mu.Lock()
	o.tail = keepTail(append(o.tail, b...))
	o.pending = keepTail(append(o.pending, b...))
	if !o.scheduled {
		o.scheduled = true
		wait := emitEvery - time.Since(o.lastSent)
		if wait < 0 {
			wait = 0
		}
		time.AfterFunc(wait, o.flush)
	}
	o.mu.Unlock()
	return len(b), nil
}

// keepTail bounds a buffer: once it holds twice the kept size, only the last MaxHookOutput bytes stay.
func keepTail(b []byte) []byte {
	if len(b) > 2*store.MaxHookOutput {
		return append([]byte(nil), b[len(b)-store.MaxHookOutput:]...)
	}
	return b
}

// flush sends what is pending (the timer calls it, and the run calls it once at the end).
func (o *output) flush() {
	o.sendMu.Lock()
	defer o.sendMu.Unlock()
	o.mu.Lock()
	chunk := string(o.pending)
	o.pending = nil
	o.scheduled = false
	o.lastSent = time.Now()
	o.mu.Unlock()
	if chunk != "" {
		o.send(chunk)
	}
}

// text returns the output so far.
func (o *output) text() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return string(o.tail)
}
