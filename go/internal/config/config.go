// Package config loads and persists rex's JSON config file.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type Config struct {
	TelegramBotToken string  `json:"telegram_bot_token,omitempty"`
	AllowedUserIDs   []int64 `json:"allowed_user_ids,omitempty"`
	TelegramChatID   int64   `json:"telegram_chat_id,omitempty"`

	OpenAIAPIKey string `json:"openai_api_key,omitempty"`
	WhisperModel string `json:"whisper_model,omitempty"`
	TTSModel     string `json:"tts_model,omitempty"`
	TTSVoice     string `json:"tts_voice,omitempty"`

	JobPort   int    `json:"job_port,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	ClaudeBin string `json:"claude_bin,omitempty"`

	// SharedChats are Telegram chats rex serves from a separate folder with
	// separate instructions, optionally open to people outside the global
	// allow-list (a collaborator on one project, say).
	SharedChats []SharedChat `json:"shared_chats,omitempty"`

	projectDir string
}

// SharedChat binds one Telegram chat to its own working folder.
//
// Turns from that chat run with Workdir as their cwd and get a system prompt
// built from the folder's own AGENT.md instead of the personal workspace's
// skills and AGENT.md. AllowedUserIDs may write in this chat only: they are
// not authorized anywhere else, so they cannot reach the main session by
// messaging the bot directly.
//
// This is a scoping convenience, not a sandbox: the agent is told to stay in
// Workdir but still runs as the same OS user as every other rex turn.
type SharedChat struct {
	Name           string  `json:"name"`
	ChatID         int64   `json:"chat_id"`
	Workdir        string  `json:"workdir"`
	AllowedUserIDs []int64 `json:"allowed_user_ids,omitempty"`

	// OnlyWhenAddressed makes rex act only on messages meant for it: an
	// @mention of the bot, a reply to one of its messages, a /command, or a
	// message that starts with one of CallNames ("rex, render scene 3").
	// Everything else is treated as people talking to each other: no turn is
	// run, and the lines are handed to the agent as context the next time it
	// is addressed.
	OnlyWhenAddressed bool     `json:"only_when_addressed,omitempty"`
	CallNames         []string `json:"call_names,omitempty"`
}

// Paths groups the resolved filesystem locations derived from a Config.
// Kept separate from Config so the on-disk JSON stays minimal.
type Paths struct {
	ProjectDir string // where config.json lives
	Workspace  string // absolute
	RexDir     string // <workspace>/.rex
	InstallDir string // dir of the rex binary / assets
	ConfigFile string
}

// ProjectDir returns the directory holding config.json.
func (c *Config) ProjectDir() string { return c.projectDir }

// DefaultProjectDir honors $REX_PROJECT_DIR, falling back to installDir.
func DefaultProjectDir(installDir string) string {
	if p := os.Getenv("REX_PROJECT_DIR"); p != "" {
		return p
	}
	return installDir
}

// Load reads config.json from projectDir. A missing file yields a zero-valued
// Config; callers that require specific fields should check them explicitly.
func Load(projectDir string) (*Config, error) {
	path := filepath.Join(projectDir, "config.json")
	cfg := &Config{projectDir: projectDir}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg, nil
}

// Save atomically writes the config back to disk.
func (c *Config) Save() error {
	path := filepath.Join(c.projectDir, "config.json")
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ResolvePaths expands the workspace and derived dirs relative to projectDir.
func (c *Config) ResolvePaths(installDir string) (Paths, error) {
	ws := c.Workspace
	if ws == "" {
		ws = "./workspace"
	}
	if !filepath.IsAbs(ws) {
		ws = filepath.Join(c.projectDir, ws)
	}
	abs, err := filepath.Abs(ws)
	if err != nil {
		return Paths{}, err
	}
	return Paths{
		ProjectDir: c.projectDir,
		Workspace:  abs,
		RexDir:     filepath.Join(abs, ".rex"),
		InstallDir: installDir,
		ConfigFile: filepath.Join(c.projectDir, "config.json"),
	}, nil
}
