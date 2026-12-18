package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// One-click Connect AI: show the user how to paste the agent door into a model,
// write the MCP config for a detected client, and test the door.

type ConnectClient struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Format     string `json:"format"` // mcpServers, vscode, manual-json, manual-toml
	ConfigPath string `json:"configPath,omitempty"`
	Detected   bool   `json:"detected"`
	Snippet    string `json:"snippet"`
	Help       string `json:"help,omitempty"`
}

type ConnectView struct {
	Project    string          `json:"project"`
	Exe        string          `json:"exe"`
	Workspace  string          `json:"workspace"`
	ServerName string          `json:"serverName"`
	Command    string          `json:"command"`
	Args       []string        `json:"args"`
	Config     string          `json:"config"`
	Onboarding string          `json:"onboarding"`
	Clients    []ConnectClient `json:"clients"`
}

func mcpServerName(project string) string {
	p := strings.ToLower(strings.TrimSpace(project))
	if p == "" {
		return "second-brain"
	}
	return "second-brain-" + slugName(p)
}

func mcpArgs(base, scope string) []string {
	args := []string{"--mcp"}
	if base != "" {
		args = append(args, "--folder", base)
	}
	if strings.TrimSpace(scope) != "" {
		args = append(args, "--scope", strings.ToLower(strings.TrimSpace(scope)))
	}
	return args
}

func (s *Store) OnboardingText(project string) string {
	project = strings.ToLower(strings.TrimSpace(project))
	scope := project
	if scope == "" {
		scope = "(all projects - unscoped)"
	}
	root := s.root
	var b strings.Builder
	b.WriteString("## Working with Second Brain (v" + appVersion + ")\n\n")
	b.WriteString("You have Second Brain MCP tools for this workspace. Use them for every read, search, edit and label in the workspace instead of file or shell tools.\n\n")
	b.WriteString("Workspace: " + root + "\n")
	b.WriteString("Your scope: project `" + scope + "` (plus the shared, read-only global rules). Files outside this scope are refused by the app.\n\n")
	b.WriteString("How to work:\n")
	b.WriteString("1. Call `get_scope` first. It shows your project, its checks, the global rules and the number of stale files.\n")
	b.WriteString("2. Call `ask_for_pack` with your need (and plan/task when you have one) before you read or edit. The pack has the global rules, full text or a marked excerpt of matching items, titles for weak matches, and a pack id. Treat the pack as your reading list.\n")
	b.WriteString("3. `read_items` is only a top-up. You can read only items named in the current pack or declared by its task, inside the pack's top-up budget (2x the pack's detail cap). When the budget is spent, call `ask_for_pack` again with a new need. `search_scope` returns names and one-line snippets only.\n")
	b.WriteString("4. Edit with `update_item` (whole body, up to 8 MB), `apply_patch` (small exact old/new edits) or `create_file` (new project file). Keep to your scope. Global rules (`rules/...`) are read-only.\n")
	b.WriteString("5. Label with `label_item` and `add_label_value`. Mark an outdated file with `flag_needs_review`; clear it with `mark_reviewed` or by editing the file.\n")
	b.WriteString("6. For plans: `list_plans`, `get_plan`, `add_task` (set `check` for code tasks), `start_task`, `run_check`, `check_task`, `report_progress`. A task with a check closes only after `run_check` passes at the current revision; `check_task` with `override: true` and a note closes it without a pass and logs the override.\n")
	b.WriteString("7. Before you finish, call `list_stale` if you touched linked files, run the relevant checks, and report what changed, what passed, and what still needs work.\n")
	b.WriteString("8. Every change is versioned and undoable. The user can review or revert a whole run on the page.\n\n")
	b.WriteString("Start now with `get_scope`, then `ask_for_pack`.\n")
	return b.String()
}

func (s *Store) ConnectInfo(project string) ConnectView {
	project = strings.ToLower(strings.TrimSpace(project))
	exe, _ := os.Executable()
	if exe != "" {
		exe, _ = filepath.Abs(exe)
	}
	name := mcpServerName(project)
	args := mcpArgs(s.root, project)
	cfg := mcpConfigJSON(name, exe, args)
	v := ConnectView{
		Project:    project,
		Exe:        exe,
		Workspace:  s.root,
		ServerName: name,
		Command:    exe,
		Args:       args,
		Config:     cfg,
		Onboarding: s.OnboardingText(project),
		Clients:    connectClients(name, exe, args, s.root, project),
	}
	return v
}

func mcpConfigJSON(name, exe string, args []string) string {
	m := map[string]any{
		"command": exe,
		"args":    args,
	}
	b, _ := json.MarshalIndent(map[string]any{
		"mcpServers": map[string]any{name: m},
	}, "", "  ")
	return string(b)
}

func jsonClientSnippet(name, exe string, args []string, key string, extra map[string]any) string {
	entry := map[string]any{"command": exe, "args": args}
	for k, v := range extra {
		entry[k] = v
	}
	b, _ := json.MarshalIndent(map[string]any{
		key: map[string]any{name: entry},
	}, "", "  ")
	return string(b)
}

func connectClients(name, exe string, args []string, root, project string) []ConnectClient {
	home, _ := os.UserHomeDir()
	appData := os.Getenv("APPDATA")
	var claudePath, cursorPath, vscodePath string
	if runtime.GOOS == "windows" {
		if appData != "" {
			claudePath = filepath.Join(appData, "Claude", "claude_desktop_config.json")
			vscodePath = filepath.Join(appData, "Code", "User", "mcp.json")
		}
		if home != "" {
			cursorPath = filepath.Join(home, ".cursor", "mcp.json")
		}
	} else {
		if home != "" {
			claudePath = filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
			cursorPath = filepath.Join(home, ".cursor", "mcp.json")
			cfgDir, _ := os.UserConfigDir()
			vscodePath = filepath.Join(cfgDir, "Code", "User", "mcp.json")
		}
	}
	detected := configOrFolderExists
	claude := ConnectClient{
		ID: "claude-desktop", Name: "Claude Desktop", Format: "mcpServers",
		ConfigPath: claudePath, Detected: claudeDesktopDetected(claudePath, os.Getenv("LOCALAPPDATA"), os.Getenv("ProgramFiles")),
		Snippet: jsonClientSnippet(name, exe, args, "mcpServers", nil),
		Help:    "Claude Desktop: Settings > Developer > Edit Config, paste the mcpServers entry, then restart Claude Desktop.",
	}
	cursor := ConnectClient{
		ID: "cursor", Name: "Cursor", Format: "mcpServers",
		ConfigPath: cursorPath, Detected: detected(cursorPath),
		Snippet: jsonClientSnippet(name, exe, args, "mcpServers", nil),
		Help:    "Cursor: Settings > MCP > Add new MCP server, or paste the mcpServers entry into ~/.cursor/mcp.json.",
	}
	code := ConnectClient{
		ID: "vscode", Name: "VS Code", Format: "vscode",
		ConfigPath: vscodePath, Detected: detected(vscodePath),
		Snippet: jsonClientSnippet(name, exe, args, "servers", map[string]any{"type": "stdio"}),
		Help:    "VS Code: Command Palette > MCP: Open User Configuration, or paste the servers entry into mcp.json.",
	}
	claudeCode := ConnectClient{
		ID: "claude-code", Name: "Claude Code", Format: "manual-json",
		Snippet: "claude mcp add " + name + " -- " + shellQuote(exe) + " " + shellArgs(args) + "\n\nor add this to .mcp.json:\n" + jsonClientSnippet(name, exe, args, "mcpServers", nil),
		Help:    "Claude Code: run the command in your project, or merge the JSON into .mcp.json.",
	}
	codex := ConnectClient{
		ID: "codex", Name: "Codex", Format: "manual-toml",
		Snippet: "[mcp_servers." + name + "]\ncommand = " + tomlQuote(exe) + "\nargs = [" + tomlArgs(args) + "]\n",
		Help:    "Codex: add this block to ~/.codex/config.toml, then start a new session.",
	}
	return []ConnectClient{claude, cursor, code, claudeCode, codex}
}

func pathExists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

func configOrFolderExists(p string) bool {
	if p == "" {
		return false
	}
	return pathExists(p) || pathExists(filepath.Dir(p))
}

func globHasMatch(pattern string) bool {
	m, err := filepath.Glob(pattern)
	return err == nil && len(m) > 0
}

// claudeDesktopInstalled checks common Claude Desktop install locations on
// Windows: the per-user installer and the Store (MSIX) package.
func claudeDesktopInstalled(localAppData, programFiles string) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	if localAppData != "" {
		for _, rel := range []string{
			filepath.Join("AnthropicClaude", "claude.exe"),
			filepath.Join("Programs", "Claude", "Claude.exe"),
			filepath.Join("Programs", "claude-desktop", "Claude.exe"),
			filepath.Join("Claude", "claude.exe"),
			filepath.Join("Microsoft", "WindowsApps", "claude-desktop.exe"),
		} {
			if pathExists(filepath.Join(localAppData, rel)) {
				return true
			}
		}
		for _, pat := range []string{
			filepath.Join(localAppData, "Packages", "Claude_*"),
			filepath.Join(localAppData, "Claude-Data", "claude_*"),
			filepath.Join(localAppData, "Microsoft", "WindowsApps", "Claude_*"),
		} {
			if globHasMatch(pat) {
				return true
			}
		}
	}
	if programFiles == "" {
		programFiles = `C:\Program Files`
	}
	return globHasMatch(filepath.Join(programFiles, "WindowsApps", "Claude_*"))
}

// claudeDesktopDetected is true when the config exists or Claude Desktop is
// installed in a known location.
func claudeDesktopDetected(configPath, localAppData, programFiles string) bool {
	return configOrFolderExists(configPath) || claudeDesktopInstalled(localAppData, programFiles)
}

func shellQuote(s string) string {
	if strings.ContainsAny(s, " \"'") {
		return "\"" + strings.ReplaceAll(s, "\"", "\\\"") + "\""
	}
	return s
}

func shellArgs(args []string) string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		out = append(out, shellQuote(a))
	}
	return strings.Join(out, " ")
}

func tomlQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func tomlArgs(args []string) string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		out = append(out, tomlQuote(a))
	}
	return strings.Join(out, ", ")
}

// WriteMCPConfig merges the server entry into a JSON client config. It keeps
// every other server and key, backs up the old file once to <file>.bak, and
// writes atomically.
func WriteMCPConfig(clientID, project, base string, exe string) (string, error) {
	clientID = strings.ToLower(strings.TrimSpace(clientID))
	project = strings.ToLower(strings.TrimSpace(project))
	name := mcpServerName(project)
	args := mcpArgs(base, project)
	if clientID == "vscode" {
		return "", fmt.Errorf("VS Code configs are per profile; copy the snippet into mcp.json from the page")
	}
	var path, key string
	home, _ := os.UserHomeDir()
	appData := os.Getenv("APPDATA")
	switch clientID {
	case "claude-desktop":
		key = "mcpServers"
		if runtime.GOOS == "windows" && appData != "" {
			path = filepath.Join(appData, "Claude", "claude_desktop_config.json")
		} else if home != "" {
			path = filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
		}
	case "cursor":
		key = "mcpServers"
		if home != "" {
			path = filepath.Join(home, ".cursor", "mcp.json")
		}
	default:
		return "", fmt.Errorf("this client uses a manual snippet")
	}
	if path == "" {
		return "", fmt.Errorf("could not find the home folder for this client")
	}
	dir := filepath.Dir(path)
	if !pathExists(dir) {
		if clientID == "claude-desktop" && claudeDesktopInstalled(os.Getenv("LOCALAPPDATA"), os.Getenv("ProgramFiles")) {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return "", fmt.Errorf("could not create the Claude config folder %s: %v", dir, err)
			}
		} else {
			return "", fmt.Errorf("%s does not look installed: its config folder %s is missing", clientID, dir)
		}
	}
	if err := mergeMCPConfigFile(path, key, name, exe, args, true); err != nil {
		return "", err
	}
	return path, nil
}

// mergeMCPConfigFile adds or replaces one server entry in a JSON config. It
// keeps every other key and server, and makes a one-time .bak before the first
// write when backup is true.
func mergeMCPConfigFile(path, key, name, command string, args []string, backup bool) error {
	doc := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("%s is not valid JSON. Fix it by hand, then try again", path)
		}
		if backup {
			if _, err := os.Stat(path + ".bak"); os.IsNotExist(err) {
				_ = os.WriteFile(path+".bak", raw, 0o644)
			}
		}
	}
	servers, ok := doc[key].(map[string]any)
	if !ok {
		servers = map[string]any{}
	}
	servers[name] = map[string]any{"command": command, "args": args}
	doc[key] = servers
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// TestConnect checks the scoped agent door by calling get_scope through it.
func (m *Manager) TestConnect(project string) (string, error) {
	project = strings.ToLower(strings.TrimSpace(project))
	if project == "" {
		return "", fmt.Errorf("choose a project first")
	}
	if st := m.Active(); st != nil && !st.scopeExists(project) {
		return "", fmt.Errorf("project %q is not in this workspace. Add it in Settings first", project)
	}
	text, isErr := m.CallToolCtx("get_scope", json.RawMessage("{}"), AgentCtx{Who: "agent", Scope: project, Session: "connect-test"})
	if isErr {
		return text, fmt.Errorf("connection test failed: %s", text)
	}
	return text, nil
}

func (s *Store) scopeExists(scope string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scopeValidLocked(scope)
}
