package sched

import (
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"time"
)

// This file models a 16 GB MacBook Air on which coding agents work. It is a model, not
// a Mac: the costs of commands, the swap penalty, and the heating are assumptions.

const (
	step     = 0.5 // seconds
	simTime  = 2 * 3600.0
	airRAM   = 16.0 // GB
	airCores = 10.0
	hotCores = 8.1 // a fanless M5 Air lost 19 % of its output
)

// shape is the memory of a job, as a share of its peak, when a share of its work is done.
type shape func(done float64) float64

func ramp(until float64) shape {
	return func(done float64) float64 { return min(1, max(0.05, done/until)) }
}

// lateLink is flat while the compiler works. The link step then takes the rest at once.
func lateLink(done float64) float64 {
	return max(0.35*ramp(0.2)(done), min(1, 0.35+13*(done-0.85)))
}

// waves is a test runner whose workers come and go.
func waves(done float64) float64 {
	return ramp(0.15)(done) * (0.75 + 0.25*math.Sin(40*done))
}

type cost struct{ peak, work float64 } // GB, and seconds on an idle Mac

// kind is a family of commands. The full cost comes up when much has changed.
type kind struct {
	name          string
	full, partial cost
	fullShare     float64
	cores         float64
	shape         shape
	weight        float64
	newArguments  float64 // share of runs with arguments that no run had before
	elsewhere     float64 // GB used by a process that himem did not start, such as docker's
}

var (
	xcodebuild = kind{"xcodebuild", cost{3.5, 150}, cost{0.5, 12}, 0.3, 6, lateLink, 2, 0, 0}
	cargoBuild = kind{"cargo build", cost{2.0, 80}, cost{0.4, 8}, 0.3, 7, lateLink, 1.5, 0, 0}
	vitest     = kind{"vitest", cost{2.2, 25}, cost{1.2, 10}, 0.5, 6, waves, 3, 0.3, 0}
	pytest     = kind{"pytest", cost{0.9, 30}, cost{0.4, 8}, 0.3, 1.5, ramp(0.3), 2, 0.7, 0}
	tsc        = kind{"tsc", cost{1.4, 15}, cost{1.2, 12}, 0.5, 1.5, ramp(0.5), 3, 0, 0}
	playwright = kind{"playwright", cost{3.0, 60}, cost{2.5, 40}, 0.5, 3, ramp(0.1), 1, 0.3, 0}
	lint       = kind{"lint", cost{0.5, 5}, cost{0.4, 4}, 0.5, 1, ramp(0.3), 3, 0, 0}
	format     = kind{"format", cost{0.1, 2}, cost{0.1, 1}, 0.5, 1, ramp(0.3), 2, 0, 0}
	docker     = kind{"docker build", cost{0.05, 60}, cost{0.05, 20}, 0.5, 0.2, ramp(0.3), 0.5, 0, 1.5}
	bundle     = kind{"next build", cost{3.0, 70}, cost{0.3, 6}, 0.3, 2, ramp(0.5), 1, 0, 0}
	large      = kind{"large", cost{5.5, 90}, cost{5.5, 90}, 0.5, 6, ramp(0.5), 1, 0, 0}
	little     = kind{"little", cost{1.2, 15}, cost{1.2, 15}, 0.5, 1, ramp(0.5), 1, 0, 0}

	mixed = []kind{xcodebuild, cargoBuild, vitest, pytest, tsc, playwright, lint, format, docker}
)

// session is one agent process. A lone session submits a command, reads the result, and
// thinks. The subagents of a bursting session start together, and then it pauses.
type session struct {
	kinds     []kind
	heavy     float64 // share of kinds[0], or zero to draw by weight
	subagents [2]int  // fewest and most, or zero for a lone session
	each      int     // commands that each subagent submits, one after the other
}

const burstPause = 400.0

func lone(n int, kinds ...kind) []session {
	return slices.Repeat([]session{{kinds: kinds}}, n)
}

func besideBurst(b session) []session { return append(lone(3, mixed...), b) }

func subagents(heavy float64) session {
	return session{kinds: []kind{xcodebuild, vitest, tsc, pytest, lint}, heavy: heavy, subagents: [2]int{6, 12}, each: 3}
}

type servers int

const (
	noServers servers = iota
	idleServers
	busyServers // each keeps 0.3 cores busy for ever
)

type scenario struct {
	name     string
	person   float64 // GB that the person's apps use
	servers  servers
	sessions []session
	shape    shape // when set, every command ramps this way
	rebase   bool  // everything costs its full price once every half hour, and little in between
}

var scenarios = []scenario{
	{name: "8 GB, idle servers", person: 8, servers: idleServers, sessions: lone(8, mixed...)},
	{name: "8 GB, busy servers", person: 8, servers: busyServers, sessions: lone(8, mixed...)},
	{name: "11 GB, idle servers", person: 11, servers: idleServers, sessions: lone(8, mixed...)},
	{name: "11 GB, busy servers", person: 11, servers: busyServers, sessions: lone(8, mixed...)},
	{name: "one large, many small", person: 8, sessions: append(lone(7, little), lone(1, large)...)},
	{name: "rebuild after rebase", person: 8, sessions: lone(8, xcodebuild, bundle, bundle), rebase: true},
	{name: "ten builds at once", person: 8, sessions: besideBurst(session{kinds: []kind{xcodebuild, cargoBuild}, heavy: 0.5, subagents: [2]int{10, 10}, each: 1})},
	{name: "burst, 20 % heavy", person: 8, sessions: besideBurst(subagents(0.2))},
	{name: "burst, 50 % heavy", person: 8, sessions: besideBurst(subagents(0.5))},
	{name: "burst, 80 % heavy", person: 8, sessions: besideBurst(subagents(0.8))},
	{name: "all ramps linear", person: 8, servers: idleServers, sessions: lone(8, mixed...), shape: ramp(0.75)},
	{name: "all ramps link late", person: 8, servers: idleServers, sessions: lone(8, mixed...), shape: lateLink},
}

// arm is one way to schedule. A nil function leaves that part as the daemon has it.
type arm struct {
	name    string
	decide  func(w *world, s Snapshot) []Decision
	arrival bool // all commands count as one session's, so they start in order of arrival
	expect  func(m Machine, command, family Record, now time.Time) Estimate
	adjust  func(s Snapshot, waiting *Job)
	machine func(*Machine) // changes what Decide is told
}

// agent submits one command at a time. It has its own random numbers, so the sequence
// of its commands is the same under every arm.
type agent struct {
	*rand.Rand
	session int
	project string
	next    float64 // time of its next command
	left    int     // commands left to submit or finish
	built   map[string]float64
}

// task is a job and what it really does.
type task struct {
	Job
	command, family string
	kind            kind
	agent           *agent
	cost            cost
	length          float64 // share of the work before it exits, below 1 when it fails
	done            float64 // seconds of work
	grownTo         Bytes
	before          float64 // unexplained memory when it started
	elsewhere       float64 // most unexplained memory since
	position        int
	overtaken       int
}

func (t *task) server() bool          { return t.agent == nil }
func (t *task) progress() float64     { return t.done / t.cost.work }
func (t *task) memory() float64       { return t.cost.peak * t.kind.shape(t.progress()) }
func (t *task) elsewhereNow() float64 { return t.kind.elsewhere * t.kind.shape(t.progress()) }

// result is one command as its agent saw it. Run is zero if it had not ended.
type result struct {
	session   int
	wait, run float64 // seconds
	overtaken int     // times its position got worse
}

type outcome struct {
	results       []result
	finished      int
	work          float64 // seconds of finished work, as an idle Mac would need
	overRAM, idle float64 // seconds, idle while a command waited
}

type world struct {
	scenario
	arm
	outcome
	now     float64
	person  *rand.Rand
	apps    float64 // GB in apps that the person opened for a while
	appsEnd float64
	agents  []*agent
	tasks   []*task // in order of submission
	scratch []Job
	history map[string]Record
	turns   Turns
	pids    int
	heat    float64
	hot     bool
	shortTo float64
	changed bool // a command arrived or ended since the last decision
}

func simulate(sc scenario, a arm, seed uint64) outcome {
	random := func(stream int) *rand.Rand { return rand.New(rand.NewPCG(seed, uint64(stream))) }
	w := &world{scenario: sc, arm: a, person: random(0), history: map[string]Record{}}
	for i, s := range sc.sessions {
		for n := range max(1, s.subagents[1]) {
			a := &agent{Rand: random(1 + 100*i + n), session: i, project: strconv.Itoa((i + n) % 3), built: map[string]float64{}}
			if s.subagents[1] == 0 {
				a.next, a.left = a.Float64()*45, math.MaxInt
			}
			w.agents = append(w.agents, a)
		}
	}
	if sc.servers != noServers {
		server := kind{name: "server", shape: ramp(5e-6), cores: map[servers]float64{busyServers: 0.3}[sc.servers]}
		for range 2 {
			w.submit(&task{command: "server", family: "server", kind: server, cost: cost{0.9, 1e6}, length: 1})
		}
	}
	for ; w.now < simTime; w.now += step {
		w.arrivals()
		w.advance()
	}
	for _, t := range w.tasks { // a command that never starts must not look like one that never waits
		w.report(t, 0)
	}
	return w.outcome
}

func (w *world) arrivals() {
	for i, s := range w.sessions {
		if s.subagents[1] == 0 || slices.ContainsFunc(w.agents, func(a *agent) bool { return a.session == i && a.left > 0 }) {
			continue
		}
		team := slices.DeleteFunc(slices.Clone(w.agents), func(a *agent) bool { return a.session != i })
		lead := team[0]
		start := w.now + burstPause*(0.5+lead.Float64())
		for _, a := range team[:s.subagents[0]+lead.IntN(s.subagents[1]-s.subagents[0]+1)] {
			a.next, a.left = start+3*a.Float64(), s.each
		}
	}
	for _, a := range w.agents {
		if a.left > 0 && w.now >= a.next {
			a.next = math.Inf(1)
			w.submit(w.draw(a))
		}
	}
}

func (w *world) draw(a *agent) *task {
	s := w.sessions[a.session]
	k := s.kinds[0]
	if x := a.Float64(); s.heavy == 0 {
		k = byWeight(s.kinds, x)
	} else if x >= s.heavy {
		k = byWeight(s.kinds[1:], (x-s.heavy)/(1-s.heavy))
	}
	full, failure, isNew, noise := a.Float64() < k.fullShare, a.Float64(), a.Float64() < k.newArguments, math.Exp(0.12*a.NormFloat64())

	family := k.name + " " + a.project
	last, built := a.built[family]
	if w.rebase {
		full = math.Floor(last/1800) != math.Floor(w.now/1800)
	}
	a.built[family] = w.now

	t := &task{command: family, family: family, kind: k, agent: a, cost: k.partial, length: 1}
	t.Delegates = k.elsewhere > 0
	if !w.arrival {
		t.Session = strconv.Itoa(a.session)
	}
	if full || !built {
		t.cost = k.full
	}
	if !built { // the first build in a worktree has records of its own
		t.command, t.family = "first "+t.command, "first "+t.family
	}
	if isNew {
		t.command += " " + strconv.Itoa(w.pids)
	}
	if failure < 0.2 {
		t.length = 0.1 + 4*failure
	}
	if w.shape != nil {
		t.kind.shape = w.shape
	}
	t.cost.peak *= noise
	t.cost.work *= noise
	return t
}

func byWeight(kinds []kind, x float64) kind {
	total := 0.0
	for _, k := range kinds {
		total += k.weight
	}
	for _, k := range kinds {
		if x -= k.weight / total; x < 0 {
			return k
		}
	}
	return kinds[len(kinds)-1]
}

func (w *world) submit(t *task) {
	w.pids++
	t.PID, t.Submitted = w.pids, at(w.now)
	w.tasks = append(w.tasks, t)
	w.changed = true
}

// advance is one step of the machine, with the policy's decisions at its start.
func (w *world) advance() {
	if w.now >= w.appsEnd {
		w.apps = max(0, 2*w.person.Float64()-1)
		w.appsEnd = w.now + 120 + 600*w.person.Float64()
	}
	unexplained := w.scenario.person + w.apps
	explained := 0.0
	for _, t := range w.tasks {
		if !t.Waiting() {
			unexplained += t.elsewhereNow()
			explained += t.memory()
		}
	}
	free := airRAM - unexplained - explained
	if free < 0 {
		w.shortTo = w.now + 20
		w.overRAM += step
	}
	w.decide(Machine{
		CPUs: airCores, RAM: gb(airRAM), Free: gb(max(0, free)),
		MemoryShort: w.now < w.shortTo,
	}, unexplained)

	wanted := 0.0
	for _, t := range w.tasks {
		if !t.Waiting() {
			wanted += t.kind.cores
		}
	}
	w.heat += (min(1, wanted/airCores) - w.heat) * step / 240
	w.hot = w.heat > 0.8 || w.hot && w.heat > 0.6
	capacity := airCores
	if w.hot {
		capacity = hotCores
	}
	speed := min(1, capacity/max(1, wanted)) / (1 + 20*max(0, -free)/airRAM) // paging slows everything

	waiting, working := false, false
	w.tasks = slices.DeleteFunc(w.tasks, func(t *task) bool {
		if t.Waiting() {
			waiting = true
			return false
		}
		working = working || !t.server()
		t.elsewhere = max(t.elsewhere, unexplained-t.before)
		t.done += step * speed
		if t.server() {
			return false
		}
		if t.progress() < t.length {
			return false
		}
		w.finish(t)
		return true
	})
	if waiting && !working {
		w.idle += step
	}
}

func (w *world) finish(t *task) {
	w.changed = true
	end := at(w.now + step)
	run := Run{Peak: t.Highest, Elsewhere: gb(t.elsewhere), Cores: t.kind.cores, Duration: end.Sub(t.Started), Clean: t.length == 1}
	m := Machine{RAM: gb(airRAM), CPUs: airCores}
	w.history[t.command] = w.history[t.command].Add(run, m, end)
	w.history["family "+t.family] = w.history["family "+t.family].Add(run, m, end)
	w.finished++
	w.work += t.done
	w.report(t, w.now+step-seconds(t.Started))

	think := 45.0
	if w.sessions[t.agent.session].subagents[1] > 0 {
		think = 15
	}
	t.agent.left--
	t.agent.next = w.now + think*t.agent.ExpFloat64()
}

func (w *world) report(t *task, run float64) {
	if t.server() {
		return
	}
	r := result{session: t.agent.session, wait: w.now - seconds(t.Submitted), run: run, overtaken: t.overtaken}
	if !t.Waiting() {
		r.wait = seconds(t.Started) - seconds(t.Submitted)
	}
	w.results = append(w.results, r)
}

// decide is the daemon: it samples, estimates, and starts what the policy says.
func (w *world) decide(m Machine, unexplained float64) {
	sample := math.Mod(w.now, 2) == 0
	for _, t := range w.tasks {
		if !t.Waiting() && (sample || w.now-seconds(t.Started) <= 1) {
			t.measure(w.now)
		}
	}
	if !sample && !w.changed {
		return
	}
	w.changed = false

	if w.arm.machine != nil {
		w.arm.machine(&m)
	}
	s := Snapshot{Now: at(w.now), Machine: m, Jobs: w.scratch[:0]}
	for _, t := range w.tasks {
		s.Jobs = append(s.Jobs, t.Job)
	}
	w.scratch = s.Jobs
	expect := Expect
	if w.expect != nil {
		expect = w.expect
	}
	tasks := map[int]*task{}
	for i, t := range w.tasks {
		if t.Waiting() {
			r, first := w.history[t.command], w.history["first "+t.command]
			if len(r.Runs) > 0 {
				r = r.Raised(first, s.Now)
			} else if len(first.Runs) > 0 {
				r = first
			}
			t.Estimate = expect(m, r, w.history["family "+t.family], s.Now)
			t.High = r.Highest(m, s.Now)
			if w.adjust != nil {
				w.adjust(s, &t.Job)
			}
			s.Jobs[i] = t.Job
			tasks[t.PID] = t
		}
	}
	w.turns.Observe(s)
	if len(tasks) == 0 {
		return
	}
	s.Turns = w.turns
	for _, d := range w.arm.decide(w, s) {
		t := tasks[d.PID]
		if t.position > 0 && d.Position > t.position {
			t.overtaken++
		}
		t.position = d.Position
		if d.Start {
			w.turns.Start(m, t.Job, d)
			t.Started, t.before = s.Now, unexplained
		}
	}
}

func (t *task) measure(now float64) {
	t.Footprint = gb(t.memory())
	t.Highest = max(t.Highest, t.Footprint)
	if t.Highest > t.grownTo*105/100 {
		t.grownTo, t.GrewAt = t.Highest, at(now)
	}
	t.Demand = t.kind.cores
	if t.Demand >= 0.1 {
		t.ProgressAt = at(now)
	}
}

var simStart = time.Unix(1_800_000_000, 0)

func at(s float64) time.Time      { return simStart.Add(time.Duration(s * float64(time.Second))) }
func seconds(t time.Time) float64 { return t.Sub(simStart).Seconds() }
func gb(x float64) Bytes          { return Bytes(x * float64(GiB)) }
