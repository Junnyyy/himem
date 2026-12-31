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
		"npx playwright test":                     "npx playwright test",
		"npx next build --turbo":                  "npx next build",
		"npx --yes next start -p 3001":            "npx next start",
		"npx next info":                           "npx next",
		"npx prettier --check .":                  "npx prettier",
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
		"Make -j4":                                "make",
		"docker compose -f a.yml --env-file .env build":   "docker build",
		"docker compose --profile dev up -d --build":      "docker build",
		"docker compose up --build":                       "",
		"docker --log-level debug build .":                "docker build",
		"mvn -V clean verify":                             "mvn",
		"mvn -v":                                          "",
		"gradle -V build":                                 "gradle build",
		"gradle dependencies --configuration compileOnly": "",
		"gradle buildEnvironment":                         "",
		"gradle -x test assemble":                         "gradle assemble",
		"gradle -m build":                                 "",
		"yarn workspaces foreach -A run build":            "yarn workspaces",
		"yarn workspaces list":                            "",
		"yarn":                                            "yarn install",
		"npm":                                             "",
		"npm typecheck":                                   "",
		"npm --silent -w web run build":                   "npm build",
		"npm -w a -w b run build":                         "npm build",
		"npm run -w web build":                            "npm build",
		"npm clean-install":                               "npm ci",
		"npm install-test":                                "npm test",
		"npm test --help":                                 "",
		"uv --cache-dir /tmp/c sync":                      "uv sync",
		"uv tool list":                                    "",
		"uv tool run ruff":                                "uv tool",
		"cargo -Z build-std build":                        "cargo build",
		"cargo build --help":                              "",
		"cargo install --list":                            "",
		"cargo test -- --list":                            "cargo test",
		"cargo run -- --help":                             "cargo run",
		"go build -h":                                     "",
		"go run ./tools/check":                            "go run ./tools/check",
		"go run -race -tags e2e ./tools/lab up a":         "go run ./tools/lab",
		"go run --tags e2e ./tools/lab":                   "go run ./tools/lab",
		"go -C sub run . -v":                              "go run .",
		"go test ./a -run B":                              "go test",
		"flutter -d macos run":                            "flutter run",
		"bazel --output_user_root x build":                "bazel build",
		"node --test-reporter spec --test":                "node test",
		"node ./node_modules/vitest/vitest.mjs run":       "node vitest",
		"make -n all":                                     "",
		"make -C sub all":                                 "make",
		"ninja -t commands":                               "",
		"swift build --show-bin-path":                     "",
		"swift package describe":                          "",
		"swift package plugin lint":                       "swift package",
		"xcodebuild -project x -list":                     "",
		"npx tsc --version":                               "",
		"cargo build --release --help":                    "",
		"npm run build --help":                            "",
		"pnpm run build --help":                           "pnpm build",
		"cargo install --version 1.2 tool":                "cargo install",
		"make -q all":                                     "",
		"make --recon":                                    "",
		"docker buildx build --call=targets .":            "",
		"docker buildx bake --print":                      "",
		"npx -y typescript-language-server --stdio":       "",
		"npx tsc --noEmit":                                "npx tsc",
		"nx show projects":                                "",
		"turbo daemon status":                             "",
		"bun pm ls":                                       "",
		"node --import tsx --test":                        "node test", "node -e --test": "", "pytest -v": "pytest", "xcodebuild -version": "",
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

func TestServersAreToldFromBuilds(t *testing.T) {
	if script := []string{"npm", "run", "next start"}; Serves(script) {
		t.Error("the name of a script made it a server")
	}
	for command, want := range map[string]bool{
		"npx next start -p 3001": true,
		"next start":             true,
		"next dev":               false,
		"npm start":              false,
		"npm run preview":        false,
		"npx next build":         false,
		"xcodebuild":             false,
		"cargo run":              false,
		"npm test":               false,
		"swift test":             false,
	} {
		if argv := strings.Fields(command); Family(argv) == "" || Serves(argv) != want {
			t.Errorf("%s: %v", command, !want)
		}
	}
}
