package top

// A pen writes for one person's terminal. The ANSI colours follow their own theme and work in
// Terminal.app. Each method is one meaning, and every meaning also has a word or a shape.
type pen struct {
	colour   bool
	home     string
	sessions sessions
}

const reset = "\x1b[m"

func (pen) bold(s string) string { return "\x1b[1m" + s + reset }
func (pen) dim(s string) string  { return "\x1b[2m" + s + reset }

// agents is what the commands of agents hold.
func (k pen) agents(s string) string { return k.paint("36", s, s) }

// apps is what the person's own apps and macOS hold.
func (k pen) apps(s string) string { return k.dim(s) }

// well is something that goes as it should.
func (k pen) well(s string) string { return k.paint("32", s, s) }

// held is something slower than it could be. It waits or shares, and nothing is wrong.
func (k pen) held(s string) string { return k.paint("33", s, k.bold(s)) }

// wrong is a Mac in trouble or a command that failed.
func (k pen) wrong(s string) string { return k.paint("1;31", s, k.bold(s)) }

func (k pen) paint(code, s, plain string) string {
	if !k.colour {
		return plain
	}
	return "\x1b[" + code + "m" + s + reset
}
