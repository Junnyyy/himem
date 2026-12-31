package main

import (
	"cmp"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

type rule func(s *scrubber, text string) string

var rules = map[string]rule{
	"Command": (*scrubber).command,
	"Family":  (*scrubber).command,
	"Failed":  (*scrubber).doctor,
	"Agent":   oneOf(agentNames()...),
	"Reason":  oneOf(sched.Reasons...),
	"Session": matching(session),
	"Finish":  matching(session),
	"Active":  matching(session),
	"Build":   matching(version),
	"Himem":   matching(version),
	"Mac":     matching(`(Mac|MacBookAir|MacBookPro|Macmini|MacStudio|MacPro|iMac|VirtualMac)\d+,\d+`),
	"MacOS":   matching(`\d+(\.\d+){0,2}`),
}

const (
	session = `\d+(/\d+)?`
	// version is that of a Go module, with what the go command adds to it.
	version = `\(devel\)|unknown|v\d+\.\d+\.\d+(-(alpha|beta|rc)\.\d+)?([-.](0\.)?\d{14}-[0-9a-f]{12})?(\+dirty)?`
)

func agentNames() []string {
	names := []string{state.NoAgent}
	for _, a := range state.Agents {
		names = append(names, a.Name)
	}
	return names
}

func oneOf[S ~string](allowed ...S) rule {
	return func(_ *scrubber, text string) string {
		if slices.Contains(allowed, S(text)) {
			return text
		}
		return ""
	}
}

func matching(pattern string) rule {
	whole := regexp.MustCompile(`^(?:` + pattern + `)$`)
	return func(_ *scrubber, text string) string { return whole.FindString(text) }
}

type scrubber struct {
	labels map[string]string
	clock  *time.Location
}

func scrub(r *Report) (replaced int) {
	s := &scrubber{map[string]string{}, testersClock(*r)}
	r.Made = readAs(r.Made, s.clock)
	s.walk(reflect.ValueOf(r).Elem(), "")
	return len(s.labels)
}

func (s *scrubber) walk(v reflect.Value, field string) {
	if v.Type() == reflect.TypeFor[time.Time]() {
		v.Set(reflect.ValueOf(s.wallClock(v.Interface().(time.Time))))
		return
	}
	switch v.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
	case reflect.String:
		text := ""
		if rebuild := rules[field]; rebuild != nil {
			text = rebuild(s, v.String())
		}
		v.SetString(text)
	case reflect.Pointer:
		if !v.IsNil() {
			s.walk(v.Elem(), field)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() || f.Anonymous {
				s.walk(v.Field(i), f.Name)
			}
		}
	case reflect.Slice, reflect.Array:
		if k := v.Type().Elem().Kind(); k == reflect.Uint8 || k == reflect.Int32 {
			v.SetZero()
			return
		}
		for i := range v.Len() {
			s.walk(v.Index(i), field)
		}
	case reflect.Map:
		s.walkMap(v, field)
	default:
		v.SetZero()
	}
}

func (s *scrubber) walkMap(v reflect.Value, field string) {
	if v.IsNil() {
		return
	}
	keys := v.MapKeys()
	slices.SortFunc(keys, func(a, b reflect.Value) int { return cmp.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
	clean := reflect.MakeMap(v.Type())
	for _, key := range keys {
		k, value := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		k.Set(key)
		value.Set(v.MapIndex(key))
		s.walk(k, field)
		s.walk(value, field)
		clean.SetMapIndex(k, value)
	}
	v.Set(clean)
}

// testersClock is one clock for the whole report, so that a change to or from summer time does not
// change how long something took.
func testersClock(r Report) *time.Location {
	var latest time.Time
	if r.State != nil {
		latest = r.State.Updated
	}
	for _, run := range r.Runs {
		if run.Submitted.After(latest) {
			latest = run.Submitted
		}
	}
	_, offset := latest.Zone()
	return time.FixedZone("", offset)
}

func (s *scrubber) wallClock(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return readAs(t.In(s.clock), time.UTC)
}

func readAs(t time.Time, clock *time.Location) time.Time {
	year, month, day := t.Date()
	hour, minute, second := t.Clock()
	return time.Date(year, month, day, hour, minute, second, t.Nanosecond(), clock)
}

var (
	commandWord = regexp.MustCompile(`[^ :]+`)
	doctorWord  = regexp.MustCompile(`\S+`)
)

func (s *scrubber) command(text string) string {
	return commandWord.ReplaceAllStringFunc(text, func(word string) string {
		if commandWords[word] {
			return word
		}
		return s.label(word)
	})
}

func (s *scrubber) doctor(line string) string {
	return doctorWord.ReplaceAllStringFunc(line, func(t string) string {
		word := strings.Trim(t, punctuation)
		if word == "" || doctorWords[word] {
			return t
		}
		return strings.Replace(t, word, s.label(word), 1)
	})
}

func (s *scrubber) label(word string) string {
	if s.labels[word] == "" {
		s.labels[word] = fmt.Sprintf("word%d", len(s.labels)+1)
	}
	return s.labels[word]
}
