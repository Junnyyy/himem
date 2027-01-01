package sched

import (
	"hash/fnv"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"time"
)

const (
	step     = 0.5
	simTime  = 2 * 3600.0
	airRAM   = 16.0
	airCores = 10.0
	hotCores = 8.1

	stalledShare = 0.02 // of a job's cores, uncalibrated
	sizeSpread   = 0.5  // standard deviation of the log of a peak from project to project, uncalibrated
)

type shape func(done float64) float64

func ramp(until float64) shape {
	return func(done float64) float64 { return min(1, max(0.05, done/until)) }
}

func lateLink(done float64) float64 {
	return max(0.35*ramp(0.2)(done), min(1, 0.35+13*(done-0.85)))
}

func waves(done float64) float64 {
	return ramp(0.15)(done) * (0.75 + 0.25*math.Sin(40*done))
}

type cost struct{ peak, work float64 }

type kind struct {
	name          string
	full, partial cost
	fullShare     float64
	cores         float64
	shape         shape
	weight        float64
	newArguments  float64
	elsewhere     float64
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
	halfCached = kind{"cargo test", cost{2.5, 40}, cost{0.1, 2}, 0.3, 6, lateLink, 1, 0.6, 0}
	little     = kind{"little", cost{1.2, 15}, cost{1.2, 15}, 0.5, 1, ramp(0.5), 1, 0, 0}
	longBuild  = kind{"long build", cost{4, 600}, cost{1, 250}, 0.4, 4, lateLink, 1, 0, 0}
	oneCore    = kind{"bundle on one core", cost{3.5, 240}, cost{0.8, 120}, 0.4, 0.9, lateLink, 1, 0, 0}
	cargoTest  = kind{"cargo test", cost{4, 60}, cost{0.4, 4}, 0.25, 6, lateLink, 1, 0, 0}

	mixed = []kind{xcodebuild, cargoBuild, vitest, pytest, tsc, playwright, lint, format, docker}
)

type session struct {
	kinds       []kind
	heavy       float64
	subagents   [2]int
	each        int
	tests       tests
	startsSmall bool // has nothing to build until a rebase
}

// tests follow each build of a session. A command with little to build then outlasts the peak of one that builds a lot.
type tests struct {
	cost
	cores      float64
	slowBuilds float64 // share of the full builds that take three times as long
	latePeaks  float64 // share of the test runs that end as high as a full build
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
	busyServers
)

type scenario struct {
	name     string
	person   float64
	servers  servers
	sessions []session
	shape    shape
	rebase   bool
	move     float64 // seconds until every agent goes to a project that himem has not seen
}

var longRuns = []scenario{
	{name: "long builds, 8 GB", person: 8, sessions: besideThree(4, session{kinds: []kind{longBuild}})},
	{name: "long builds, 11 GB", person: 11, sessions: besideThree(4, session{kinds: []kind{longBuild}})},
	{name: "one core, 11 GB", person: 11, sessions: besideThree(5, session{kinds: []kind{oneCore}})},
	{name: "long tests, 8 GB", person: 8, sessions: besideThree(5, runsTests(0, 0))},
	{name: "odd tests, 11 GB", person: 11, sessions: besideThree(5, runsTests(0.3, 0.1))},
}

func besideThree(n int, s session) []session {
	return append(lone(3, mixed...), slices.Repeat([]session{s}, n)...)
}

func runsTests(slowBuilds, latePeaks float64) session {
	return session{kinds: []kind{cargoTest}, tests: tests{cost{1, 200}, 1.5, slowBuilds, latePeaks}}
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

var newProjects = []scenario{
	{name: "8 GB, builds", person: 8, servers: idleServers, sessions: lone(8, mixed...), move: 1200},
	{name: "11 GB, builds", person: 11, servers: idleServers, sessions: lone(8, mixed...), move: 1200},
	{name: "6 GB, a rare large test", person: 6, sessions: append(lone(4, testsWithLarge(0.1)), lone(3, mixed...)...), move: 1200},
	{name: "10 GB, half-cached tests", person: 10, sessions: append(lone(5, halfCached), lone(3, mixed...)...), move: 1200},
}

func testsWithLarge(share float64) kind {
	return kind{
		name: "go test", full: cost{7, 60}, partial: cost{0.1, 6}, fullShare: share,
		cores: 4, shape: ramp(0.5), weight: 1, newArguments: 0.7,
	}
}

type arm struct {
	name    string
	decide  func(w *world, s Snapshot) []Decision
	arrival bool
	expect  func(m Machine, command, family Record, now time.Time) Estimate
	adjust  func(s Snapshot, waiting *Job)
	machine func(*Machine)
	oracle  bool
	peaks   bool
}

type agent struct {
	*rand.Rand
	session int
	project string
	next    float64
	left    int
	built   map[string]float64
}

type task struct {
	Job
	keys      Keys
	kind      kind
	agent     *agent
	cost      cost
	length    float64
	done      float64
	grownTo   Bytes
	before    float64
	elsewhere float64
	position  int
	overtaken int
	tests     tests
	latePeak  bool
}

func (t *task) server() bool          { return t.agent == nil }
func (t *task) progress() float64     { return t.done / (t.cost.work + t.tests.work) }
func (t *task) testing() bool         { return t.done >= t.cost.work && t.tests.work > 0 }
func (t *task) elsewhereNow() float64 { return t.kind.elsewhere * t.kind.shape(t.progress()) }

func (t *task) memory() float64 {
	if !t.testing() {
		return t.cost.peak * t.kind.shape(t.done/t.cost.work)
	}
	if t.latePeak && t.progress() > 0.9 {
		return t.kind.full.peak
	}
	return t.tests.peak
}

func (t *task) highest() float64 {
	if t.latePeak {
		return t.kind.full.peak
	}
	return max(t.cost.peak, t.tests.peak)
}

func (t *task) cores() float64 {
	if t.testing() {
		return t.tests.cores
	}
	return t.kind.cores
}

func (t *task) usualCores() float64 {
	building := t.cost.work / (t.cost.work + t.tests.work)
	return building*t.kind.cores + (1-building)*t.tests.cores
}

type result struct {
	session   int
	kind      string
	wait, run float64
	overtaken int
}

type outcome struct {
	results       []result
	finished      int
	work          float64
	overRAM, idle float64
}

type world struct {
	scenario
	arm
	outcome
	seed    uint64
	now     float64
	person  *rand.Rand
	apps    float64
	appsEnd float64
	agents  []*agent
	tasks   []*task
	scratch []Job
	history History
	turns   Turns
	pids    int
	heat    float64
	hot     bool
	shortTo float64
	changed bool
	swapped bool
}

func simulate(sc scenario, a arm, seed uint64) outcome {
	random := func(stream int) *rand.Rand { return rand.New(rand.NewPCG(seed, uint64(stream))) }
	w := &world{scenario: sc, arm: a, seed: seed, person: random(0), history: NewHistory()}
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
			w.submit(&task{kind: server, cost: cost{0.9, 1e6}, length: 1})
		}
	}
	for ; w.now < simTime; w.now += step {
		w.arrivals()
		w.advance()
	}
	for _, t := range w.tasks {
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

	family, size := k.name+" "+a.project, 1.0
	if w.move > 0 {
		family += " " + strconv.Itoa(int(w.now/w.move))
		size = w.sizeOf(family)
	}
	last, built := a.built[family]
	if w.rebase {
		full = math.Floor(last/1800) != math.Floor(w.now/1800)
	}
	a.built[family] = w.now

	t := &task{kind: k, agent: a, cost: k.partial, length: 1}
	t.Delegates = k.elsewhere > 0
	if !w.arrival {
		t.Session = strconv.Itoa(a.session)
	}
	if full || !built && !s.startsSmall {
		t.cost = k.full
	}
	command := family
	if isNew {
		command += " " + strconv.Itoa(w.pids)
	}
	t.keys = KeysOf(!built || isNew, command, family)
	if failure < 0.2 {
		t.length = 0.1 + 4*failure
	}
	if w.shape != nil {
		t.kind.shape = w.shape
	}
	t.cost.peak *= noise * size
	t.cost.work *= noise
	if s.tests.work > 0 {
		t.tests, t.latePeak = s.tests, a.Float64() < s.tests.latePeaks
		t.tests.work *= noise
		if slow := a.Float64() < s.tests.slowBuilds; slow && (full || !built) {
			t.cost.work *= 3
		}
	}
	return t
}

func (w *world) sizeOf(family string) float64 {
	h := fnv.New64a()
	h.Write([]byte(family))
	return math.Exp(sizeSpread * rand.New(rand.NewPCG(w.seed, h.Sum64())).NormFloat64())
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
	w.swapped = free < 0
	if w.swapped {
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
			wanted += t.cores()
		}
	}
	w.heat += (min(1, wanted/airCores) - w.heat) * step / 240
	w.hot = w.heat > 0.8 || w.hot && w.heat > 0.6
	capacity := airCores
	if w.hot {
		capacity = hotCores
	}
	speed := min(1, capacity/max(1, wanted)) / (1 + 20*max(0, -free)/airRAM)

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
	run := Run{Peak: t.Highest, Elsewhere: gb(t.elsewhere), Cores: t.usualCores(), Duration: end.Sub(t.Started), Clean: t.length == 1}
	m := Machine{RAM: gb(airRAM), CPUs: airCores}
	w.history.Learn(t.keys, run, m, end)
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
	r := result{session: t.agent.session, kind: t.kind.name, wait: w.now - seconds(t.Submitted), run: run, overtaken: t.overtaken}
	if !t.Waiting() {
		r.wait = seconds(t.Started) - seconds(t.Submitted)
	}
	w.results = append(w.results, r)
}

func (w *world) decide(m Machine, unexplained float64) {
	sample := math.Mod(w.now, 2) == 0
	for _, t := range w.tasks {
		if !t.Waiting() && (sample || w.now-seconds(t.Started) <= 1) {
			t.measure(w.now, w.swapped && !w.oracle)
			if w.peaks {
				t.GrewAt = at(w.now)
			}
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
			command, family := w.history.withFirstRuns(t.keys.Command, s.Now), w.history.withFirstRuns(t.keys.Family, s.Now)
			t.Estimate = expect(m, command, family, s.Now)
			t.High = command.Highest(m, s.Now)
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
			if w.peaks {
				t.Estimate.Memory = gb(t.highest())
				t.Estimate.Most = t.Estimate.Memory
			}
		}
	}
}

func (t *task) measure(now float64, stalled bool) {
	t.Footprint = gb(t.memory())
	t.Highest = max(t.Highest, t.Footprint)
	if t.Highest > t.grownTo*105/100 {
		t.grownTo, t.GrewAt = t.Highest, at(now)
	}
	t.Demand = t.cores()
	if stalled {
		t.Demand *= stalledShare
	}
	if t.Demand >= 0.1 {
		t.ProgressAt = at(now)
	}
}

var simStart = time.Unix(1_800_000_000, 0)

func at(s float64) time.Time      { return simStart.Add(time.Duration(s * float64(time.Second))) }
func seconds(t time.Time) float64 { return t.Sub(simStart).Seconds() }
func gb(x float64) Bytes          { return Bytes(x * float64(GiB)) }
