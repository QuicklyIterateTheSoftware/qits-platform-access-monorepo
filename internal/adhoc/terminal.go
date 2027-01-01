package adhoc

// terminal is what shows below the heading: an agent's harness in a workspace,
// or a screen of qits.
type terminal interface {
	// pieces is what it shows. The channel closes when the harness has ended.
	pieces() <-chan piece
	write(raw []byte)
	resize(width, height int)
}

// piece is some output, or news about the terminal.
type piece struct {
	raw      []byte
	replay   bool    // raw was shown before: nobody waits for an answer to it
	fresh    bool    // from here on it is another terminal, which begins empty
	command  string  // with fresh: whose it is
	note     *string // for the heading, until the next fresh one
	block    *string // why no message is typed into the prompt; empty when nothing the person did is in the way
	held     *bool   // with block: whether the person blocked the platform's messages; nil when the daemon cannot do that
	dialog   *bool   // with block: whether a dialog is open; nil when the daemon does not know
	starting *bool   // with block: whether the harness is still starting; nil when the daemon does not say
}
