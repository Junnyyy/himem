package top

// A pen writes for one person's terminal. The ANSI colours follow their own theme and work in
// Terminal.app. Every meaning also has a word or a shape.
type pen struct {
	colour   bool
	home     string
	sessions sessions
}

const reset = "\x1b[m"

func (pen) bold(s string) string { return "\x1b[1m" + s + reset }
func (pen) dim(s string) string  { return "\x1b[2m" + s + reset }

func (k pen) agents(s string) string { return k.paint("36", s, s) }

func (k pen) apps(s string) string { return k.dim(s) }

func (k pen) well(s string) string { return k.paint("32", s, s) }

func (k pen) caution(s string) string { return k.paint("33", s, k.bold(s)) }

func (k pen) wrong(s string) string { return k.paint("1;31", s, k.bold(s)) }

func (k pen) paint(code, s, plain string) string {
	if !k.colour {
		return plain
	}
	return "\x1b[" + code + "m" + s + reset
}
