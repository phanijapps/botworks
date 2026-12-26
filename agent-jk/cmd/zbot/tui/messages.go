package tui

import (
	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
)

// The messages the model consumes (tui-observe D-T2): results of tea.Cmds
// and the stream readers — never a read inside Update or View. Every
// stream message names its session: Update renders it only while that
// thread is open (a send that outlives a move to another thread ends
// silently there).
type (
	// rosterMsg is the sessions list (grouped in the model).
	rosterMsg struct {
		list *c.SessionList
		err  error
	}
	// streamStartedMsg: the selected session's stream is reading; Update
	// records the cancel (the previous stream's is cancelled first).
	streamStartedMsg struct {
		id     string
		cancel func()
	}
	// framesMsg is a batch from a session's stream; done means the stream
	// ended (reconnect is a later slice).
	framesMsg struct {
		id     string
		frames []sse.Frame
		done   bool
	}
	// streamErrMsg is a stream's terminal (or startup) error.
	streamErrMsg struct {
		id  string
		err error
	}
	// sendFramesMsg is a batch of a composer send's frames.
	sendFramesMsg struct {
		session string
		frames  []sse.Frame
	}
	// sendDoneMsg ends a composer send; err is a typed/transport failure
	// (a 409 busy, a 404, a transport error, the deadline).
	sendDoneMsg struct {
		session string
		err     error
	}
	// modelMsg is the catalog's first model ("" = none: the composer is off).
	modelMsg struct {
		model string
		err   error
	}
	// createdMsg is a new research session.
	createdMsg struct {
		sess *c.Session
		err  error
	}
)
