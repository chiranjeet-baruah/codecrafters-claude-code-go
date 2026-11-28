package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/codecrafters-io/claude-code-starter-go/internal/adapter/outbound/local"
	"github.com/codecrafters-io/claude-code-starter-go/internal/adapter/outbound/openrouter"
	"github.com/codecrafters-io/claude-code-starter-go/internal/application"
	"github.com/codecrafters-io/claude-code-starter-go/internal/port/inbound"
)

func main() {
	prompt := parsePrompt()
	skills, err := local.DiscoverSkills(".claude/skills")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	lspClient, err := local.LSPClientFromEnvironment()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error initializing LSP client: %v\n", err)
		os.Exit(1)
	}
	if lspClient != nil {
		fmt.Fprintln(os.Stderr, "LSP client connected")
	}
	var agent inbound.Agent = application.NewAgent(openrouter.NewFromEnv(lspClient != nil), local.ToolRunner{LSP: lspClient}, local.SkillStore{}, skills)
	session, err := agent.Start(context.Background(), prompt)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "Logs from your program will appear here!")
	answer, err := session.Run(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(answer)
}

func parsePrompt() string {
	var prompt string
	flag.StringVar(&prompt, "p", "", "Prompt to send to LLM")
	flag.Parse()
	if prompt == "" {
		panic("Prompt must not be empty")
	}
	return prompt
}
