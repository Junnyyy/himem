package caller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFamilies(t *testing.T) {
	for command, want := range map[string]string{
		"git rebase":             "",
		"cargo --version":        "",
		"cargo metadata":         "",
		"go env":                 "",
		"pnpm list":              "",
		"pnpm --filter web list": "",
		"pnpm -w list":           "",
		"npm whoami":             "",
		"node index.js":          "",
		"ruff check":             "",
		"cmake -S .":             "",
		"docker ps":              "",
		"uv --version":           "",
		"/bin/cargo +nightly test --token secret": "cargo test",
		"cargo --config x build":                  "cargo build",
		"go -C repo test ./...":                   "go test",
		"swift test":                              "swift test",
		"xcodebuild -project demo":                "xcodebuild",
		"make -j4":                                "make",
		"ninja":                                   "ninja",
		"cmake --build .":                         "cmake",
		"gradle compile":                          "gradle compile",
		"gradlew assemble":                        "gradlew assemble",
		"mvn verify":                              "mvn",
		"bazel --output_base x build":             "bazel build",
		"docker --context x buildx build":         "docker build",
		"pnpm --filter web build":                 "pnpm build",
		"pnpm dev":                                "pnpm dev",
		"pnpm run build":                          "pnpm build",
		"pnpm -w typecheck":                       "pnpm typecheck",
		"npm run-script typecheck":                "npm typecheck",
		"npm ci":                                  "npm ci",
		"yarn workspace web test":                 "yarn test",
		"bun test":                                "bun test",
		"node --test":                             "node test",
		"node ./node_modules/jest/bin/jest.js":    "node jest",
		"npx playwright test":                     "npx playwright",
		"vitest run":                              "vitest",
		"jest":                                    "jest",
		"playwright test":                         "playwright test",
		"turbo run lint":                          "turbo lint",
		"nx build app":                            "nx build",
		"vite":                                    "vite",
		"next dev":                                "next dev",
		"tsc -b":                                  "tsc",
		"eslint .":                                "eslint",
		"pytest a::test_b":                        "pytest",
		"tox":                                     "tox",
		"uv run pytest":                           "uv run",
		"pod install":                             "pod install",
		"fastlane ios":                            "fastlane ios",
		"flutter build":                           "flutter build",
		"node --import tsx --test":                "node test", "node -e --test": "", "pytest -v": "pytest", "xcodebuild -version": "",
	} {
		if got := Family(strings.Fields(command)); got != want {
			t.Errorf("%s -> %q, want %q", command, got, want)
		}
	}
}

func TestProject(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"main/.git/worktrees/other", "main/web", "other/web", "bad"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range map[string]string{"other/.git": "gitdir: ../main/.git/worktrees/other\n", "main/.git/worktrees/other/commondir": "../..\n"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, b := project(root+"/main/web"), project(root+"/other/web")
	if a != b || a == project(root+"/main") || a == project(root+"/bad") || a < 0 || a > ProjectMask {
		t.Fatalf("project keys %x, %x", a, b)
	}
}

func TestExternalBuildsEnd(t *testing.T) {
	for _, cmd := range []string{"docker run app", "docker compose up", "docker buildx ls", "gradle tasks", "gradle run", "gradlew bootRun", "gradle build --continuous", "gradlew -t test", "gradlew --status"} {
		if f := Family(strings.Fields(cmd)); f != "" {
			t.Errorf("%s scheduled as %s", cmd, f)
		}
	}
	for _, cmd := range []string{"docker build .", "docker buildx bake", "docker compose build", "gradlew :app:assembleDebug", "gradle clean build", "gradlew testDebugUnitTest"} {
		args := strings.Fields(cmd)
		if Family(args) == "" || !External(args[0]) {
			t.Error(cmd)
		}
	}
	if External("make") {
		t.Fatal("make is measured in its tree")
	}
}
