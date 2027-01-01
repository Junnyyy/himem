package mac

import (
	"os"
	"reflect"
	"testing"
)

func TestAppName(t *testing.T) {
	for path, want := range map[string]string{
		"/Applications/Browser.app/Contents/MacOS/Browser":                                                         "Browser",
		"/Applications/Browser.app/Contents/Frameworks/F.framework/Helpers/Browser Helper.app/Contents/MacOS/x":    "Browser",
		"/System/Applications/Messages.app/Contents/MacOS/Messages":                                                "Messages",
		"/System/Library/CoreServices/Dock.app/Contents/MacOS/Dock":                                                "",
		"/System/Library/Frameworks/WebKit.framework/XPCServices/W.xpc/Contents/MacOS/com.apple.WebKit.WebContent": "",
		"/opt/homebrew/bin/node": "",
		"":                       "",
	} {
		if got := appName(path); got != want {
			t.Errorf("%q: %q, want %q", path, got, want)
		}
	}
}

func TestSumOfApps(t *testing.T) {
	id := func(pid int) ID { return ID{pid, uint64(pid)} }
	all := []process{
		{id(10), 1, "Editor", 100, false},
		{id(11), 10, "Editor", 200, false},
		{id(20), 1, "Browser", 900, false},
		{id(30), 10, "Editor", 10, false},
		{id(31), 30, "Editor", 5000, false},
		{id(32), 31, "", 7000, false},
		{id(40), 1, "", 8000, false},
		{id(50), 1, "Browser", 0, true},
		{id(60), 1, "Chat", 50, false},
	}
	job, reusedPID := id(30), ID{PID: 60, Start: 1}
	got := sum(all, []ID{job, reusedPID})
	want := Apps{Largest: []App{{"Browser", 900}, {"Editor", 300}, {"Chat", 50}}, UnreadProcesses: 1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}

func TestAppsStayUnnamedWhenMostProcessesAreUnreadable(t *testing.T) {
	all := []process{{ID{1, 1}, 0, "Editor", 100, false}, {ID{2, 2}, 0, "", 0, true}, {ID{3, 3}, 0, "", 0, true}}
	job := ID{4, 4}
	for pid := 4; pid < 10; pid++ {
		all = append(all, process{ID{pid, uint64(pid)}, 4, "", 100, false})
	}
	if got := sum(all, []ID{job}); len(got.Largest) > 0 || got.UnreadProcesses != 2 {
		t.Errorf("%+v", got)
	}
}

func TestResponsibleProcessIsFound(t *testing.T) {
	if responsibility() == 0 {
		t.Fatal("macOS has no responsibility_get_pid_responsible_for_pid; apps lose their XPC services")
	}
	if path := executable(responsible(os.Getpid())); path == "" {
		t.Error("no executable for the responsible process")
	}
}

func BenchmarkReadApps(b *testing.B) {
	var apps Apps
	var err error
	for b.Loop() {
		apps, err = ReadApps(nil)
	}
	if err != nil || len(apps.Largest) == 0 {
		b.Fatalf("%d apps, %v", len(apps.Largest), err)
	}
	b.ReportMetric(float64(apps.UnreadProcesses), "unread")
}
