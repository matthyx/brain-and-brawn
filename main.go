package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/acp-go-sdk"
)

// LocalClient implements the acp.Client interface
type LocalClient struct {
	Name           string
	terminals      map[string]*terminalSession
	mu             sync.Mutex
	lastText       string
	charCount      int
	firstChunkTime time.Time // Track time to first response chunk
}

type terminalSession struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	output []byte
	mu     sync.Mutex
	done   chan struct{}
}

const (
	ColorReset = "\033[0m"
	ColorCyan  = "\033[36m"
	ColorMag   = "\033[35m"
	ColorYel   = "\033[33m"
	ColorGray  = "\033[90m"
	ColorBold  = "\033[1m"
	ColorGreen = "\033[32m"
	ColorRed   = "\033[31m"

	DefaultTimeout       = 5 * time.Minute
	DefaultRetryAttempts = 3
	RetryDelay           = 2 * time.Second
)

var (
	activeAgent string
	muPrint     sync.Mutex
)

func getAgentColor(name string) string {
	switch name {
	case "Gemini":
		return ColorCyan
	case "Cerebras":
		return ColorMag
	default:
		return ColorYel
	}
}

func (c *LocalClient) SessionUpdate(ctx context.Context, params acp.SessionNotification) error {
	muPrint.Lock()
	defer muPrint.Unlock()

	printHeader := func(suffix string) {
		agentID := c.Name + suffix
		if activeAgent != agentID {
			if activeAgent != "" {
				fmt.Println()
			}
			fmt.Printf("%s[%s]%s ", getAgentColor(c.Name), c.Name, ColorReset)
			activeAgent = agentID
		}
	}

	u := params.Update

	// 1. Text chunks
	if u.AgentMessageChunk != nil {
		contentBlock := u.AgentMessageChunk.Content
		if contentBlock.Text != nil {
			text := contentBlock.Text.Text
			printHeader("")
			fmt.Print(text)
			c.mu.Lock()
			c.lastText += text
			c.charCount += len(text)
			if c.firstChunkTime.IsZero() {
				c.firstChunkTime = time.Now()
			}
			c.mu.Unlock()
		}
	} else if u.AgentThoughtChunk != nil {
		// 2. Thought chunks - suppress for cleaner output
		return nil
	} else if u.Plan != nil {
		// 3. Plan updates
		printHeader("")
		fmt.Printf("📝 Updating plan...")
	} else if u.ToolCall != nil {
		// 4. Tool calls -简洁输出
		toolCall := u.ToolCall
		printHeader("")
		fmt.Printf("%s%s%s ⏳\n", ColorGray+ColorBold, toolCall.Title, ColorReset)
		activeAgent = "" // Reset header for next output
	} else if u.ToolCallUpdate != nil {
		// 5. Tool updates - show errors for debugging
		update := u.ToolCallUpdate
		if update.Status != nil {
			status := *update.Status
			if status == "in_progress" || status == "completed" {
				return nil // Silent for common states
			}
			if status == "error" || status == "failed" {
				printHeader("")
				fmt.Printf("❌ %s failed (status: %s)\n", update.ToolCallId, status)
				activeAgent = ""
			}
		}
	}
	return nil
}

func (c *LocalClient) RequestPermission(ctx context.Context, params acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	// Auto-approve for demo purposes
	if len(params.Options) > 0 {
		return acp.RequestPermissionResponse{
			Outcome: acp.RequestPermissionOutcome{Selected: &acp.RequestPermissionOutcomeSelected{OptionId: params.Options[0].OptionId}},
		}, nil
	}
	return acp.RequestPermissionResponse{}, fmt.Errorf("no permission options provided")
}

func (c *LocalClient) ReadTextFile(ctx context.Context, params acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	log.Printf("%s📖 Reading %s%s\n", ColorGray, params.Path, ColorReset)
	content, err := os.ReadFile(params.Path)
	if err != nil {
		log.Printf("%s❌ Read failed for %s: %v%s\n", ColorRed, params.Path, err, ColorReset)
		return acp.ReadTextFileResponse{}, fmt.Errorf("failed to read file '%s': %w", params.Path, err)
	}
	log.Printf("%s✅ Read successful for %s (%d bytes)%s\n", ColorGreen, params.Path, len(content), ColorReset)
	return acp.ReadTextFileResponse{Content: string(content)}, nil
}

func (c *LocalClient) WriteTextFile(ctx context.Context, params acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	log.Printf("%s📝 Writing %d bytes to %s%s\n", ColorGray, len(params.Content), params.Path, ColorReset)
	if err := os.WriteFile(params.Path, []byte(params.Content), 0644); err != nil {
		log.Printf("%s❌ Write failed for %s: %v%s\n", ColorRed, params.Path, err, ColorReset)
		return acp.WriteTextFileResponse{}, fmt.Errorf("failed to write file '%s': %w", params.Path, err)
	}
	log.Printf("%s✅ Write successful for %s%s\n", ColorGreen, params.Path, ColorReset)
	return acp.WriteTextFileResponse{}, nil
}

func (c *LocalClient) CreateTerminal(ctx context.Context, params acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.terminals == nil {
		c.terminals = make(map[string]*terminalSession)
	}

	shell := "/bin/bash"
	if _, err := os.Stat("/bin/bash"); os.IsNotExist(err) {
		shell = "/bin/sh"
	}

	cmd := exec.Command(shell)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return acp.CreateTerminalResponse{}, fmt.Errorf("failed to create stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return acp.CreateTerminalResponse{}, fmt.Errorf("failed to create stdout pipe: %w", err)
	}

	id := fmt.Sprintf("term-%d", len(c.terminals))
	session := &terminalSession{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
		done:   make(chan struct{}),
	}

	if err := cmd.Start(); err != nil {
		return acp.CreateTerminalResponse{}, fmt.Errorf("failed to start shell '%s': %w", shell, err)
	}

	go func() {
		buf := make([]byte, 1024)
		for {
			n, err := stdout.Read(buf)
			if n > 0 {
				session.mu.Lock()
				session.output = append(session.output, buf[:n]...)
				session.mu.Unlock()
			}
			if err != nil {
				break
			}
		}
		close(session.done)
	}()

	c.terminals[id] = session
	return acp.CreateTerminalResponse{
		TerminalId: id,
	}, nil
}

func (c *LocalClient) TerminalOutput(ctx context.Context, params acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	c.mu.Lock()
	session, ok := c.terminals[params.TerminalId]
	c.mu.Unlock()
	if !ok {
		return acp.TerminalOutputResponse{}, fmt.Errorf("terminal not found")
	}

	session.mu.Lock()
	out := string(session.output)
	session.output = nil
	session.mu.Unlock()

	return acp.TerminalOutputResponse{
		Output: out,
	}, nil
}

func (c *LocalClient) ReleaseTerminal(ctx context.Context, params acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	c.mu.Lock()
	session, ok := c.terminals[params.TerminalId]
	delete(c.terminals, params.TerminalId)
	c.mu.Unlock()
	if !ok {
		return acp.ReleaseTerminalResponse{}, fmt.Errorf("terminal not found")
	}
	return acp.ReleaseTerminalResponse{}, session.cmd.Process.Kill()
}

func (c *LocalClient) WaitForTerminalExit(ctx context.Context, params acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	c.mu.Lock()
	session, ok := c.terminals[params.TerminalId]
	c.mu.Unlock()
	if !ok {
		return acp.WaitForTerminalExitResponse{}, fmt.Errorf("terminal not found")
	}
	<-session.done
	var exitCode int = 0
	return acp.WaitForTerminalExitResponse{
		ExitCode: &exitCode,
	}, nil
}

func (c *LocalClient) KillTerminalCommand(ctx context.Context, params acp.KillTerminalCommandRequest) (acp.KillTerminalCommandResponse, error) {
	c.mu.Lock()
	session, ok := c.terminals[params.TerminalId]
	c.mu.Unlock()
	if !ok {
		return acp.KillTerminalCommandResponse{}, fmt.Errorf("terminal not found")
	}
	return acp.KillTerminalCommandResponse{}, session.cmd.Process.Signal(os.Interrupt)
}

type AgentConnection struct {
	Conn      *acp.ClientSideConnection
	Client    *LocalClient
	SessionID acp.SessionId
	Cmd       *exec.Cmd
}

type Orchestrator struct {
	Copilot  *AgentConnection
	Cerebras *AgentConnection
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
}

func startAgent(ctx context.Context, name string, cmd *exec.Cmd) (*AgentConnection, error) {
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("%s: failed to get stdin pipe: %w", name, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("%s: failed to get stdout pipe: %w", name, err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%s: failed to start command '%s': %w", name, cmd.String(), err)
	}

	client := &LocalClient{Name: name}
	conn := acp.NewClientSideConnection(client, stdin, stdout)

	// Initialize with timeout
	initCtx, initCancel := context.WithTimeout(ctx, 30*time.Second)
	defer initCancel()

	initStart := time.Now()
	_, err = conn.Initialize(initCtx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientCapabilities: acp.ClientCapabilities{
			Fs: acp.FileSystemCapability{
				ReadTextFile:  true,
				WriteTextFile: true,
			},
			Terminal: true,
		},
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%s: initialization timeout after 30s (check if '%s' is running properly)", name, cmd.String())
		}
		return nil, fmt.Errorf("%s: failed to initialize: %w", name, err)
	}
	log.Printf("%s⏱️ %s initialized in %v%s\n", ColorGray, name, time.Since(initStart).Round(time.Millisecond), ColorReset)

	// Create Session with timeout
	sessionCtx, sessionCancel := context.WithTimeout(ctx, 30*time.Second)
	defer sessionCancel()

	cwd, err := os.Getwd()
	if err != nil {
		log.Printf("Warning: could not get working directory: %v", err)
		cwd = "."
	}

	sessionStart := time.Now()
	sessionResult, err := conn.NewSession(sessionCtx, acp.NewSessionRequest{
		Cwd:        cwd,
		McpServers: []acp.McpServer{},
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%s: session creation timeout after 30s", name)
		}
		return nil, fmt.Errorf("%s: failed to create session: %w", name, err)
	}
	log.Printf("%s⏱️ %s session created in %v%s\n", ColorGray, name, time.Since(sessionStart).Round(time.Millisecond), ColorReset)

	return &AgentConnection{
		Conn:      conn,
		Client:    client,
		SessionID: sessionResult.SessionId,
		Cmd:       cmd,
	}, nil
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		sig := <-sigChan
		log.Printf("\n%s🛑 Received signal: %v%s\n", ColorYel, sig, ColorReset)
		log.Printf("%s⏳ Gracefully shutting down...%s\n", ColorYel, ColorReset)
		cancel()
	}()

	// 1. Spawn Copilot (The Brain)
	cpCmd := exec.Command("copilot", "--acp", "--model", "gemini-3-pro-preview", "--yolo")
	cpConn, err := startAgent(ctx, "Gemini", cpCmd)
	if err != nil {
		log.Fatalf("Failed to start Copilot: %v", err)
	}
	defer cleanupAgent(cpConn)

	// 2. Spawn Cerebras (The Brawn)
	cbCmd := exec.Command("cerebras-cli", "acp")
	cbConn, err := startAgent(ctx, "Cerebras", cbCmd)
	if err != nil {
		log.Fatalf("Failed to start Cerebras: %v", err)
	}
	defer cleanupAgent(cbConn)

	orch := &Orchestrator{
		Copilot:  cpConn,
		Cerebras: cbConn,
		ctx:      ctx,
		cancel:   cancel,
	}

	fmt.Printf("\n%s🚀 Orchestrator Ready (Gemini + Cerebras)%s\n", ColorBold, ColorReset)
	fmt.Println("Enter your prompt:")

	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			log.Printf("\n%s👋 Goodbye!%s\n", ColorGreen, ColorReset)
			return
		default:
			userInput := scanner.Text()
			if userInput != "" {
				orch.HandleWorkflow(ctx, userInput)
			}
			fmt.Printf("\n%sEnter your prompt:%s\n", ColorBold, ColorReset)
			activeAgent = ""
		}
	}

	if err := scanner.Err(); err != nil {
		log.Printf("Error reading input: %v", err)
	}
}

func cleanupAgent(conn *AgentConnection) {
	if conn == nil {
		return
	}
	if conn.Cmd.Process != nil {
		log.Printf("%s🧹 Cleaning up %s agent...%s\n", ColorGray, conn.Client.Name, ColorReset)
		if err := conn.Cmd.Process.Signal(syscall.SIGTERM); err != nil {
			log.Printf("Warning: failed to send SIGTERM to %s: %v", conn.Client.Name, err)
		}

		time.Sleep(100 * time.Millisecond)
		if err := conn.Cmd.Process.Kill(); err != nil {
			log.Printf("Warning: failed to kill %s: %v", conn.Client.Name, err)
		} else {
			log.Printf("%s✅ Cleaned up %s agent%s\n", ColorGreen, conn.Client.Name, ColorReset)
		}
	}
}

func promptWithRetry(ctx context.Context, conn *acp.ClientSideConnection, sessionID acp.SessionId, prompt string, agentName string, client *LocalClient) error {
	for attempt := 1; attempt <= DefaultRetryAttempts; attempt++ {
		timeoutCtx, cancel := context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()

		client.mu.Lock()
		client.charCount = 0
		client.firstChunkTime = time.Time{}
		client.mu.Unlock()

		startTime := time.Now()
		_, err := conn.Prompt(timeoutCtx, acp.PromptRequest{
			SessionId: sessionID,
			Prompt: []acp.ContentBlock{
				acp.TextBlock(prompt),
			},
		})
		elapsed := time.Since(startTime)

		if err == nil {
			client.mu.Lock()
			charCount := client.charCount
			timeToFirstChunk := time.Duration(0)
			if !client.firstChunkTime.IsZero() {
				timeToFirstChunk = client.firstChunkTime.Sub(startTime)
			}
			client.mu.Unlock()

			throughput := float64(charCount) / elapsed.Seconds()
			log.Printf("%s⏱️ %s completed in %v (%.0f B, ~%.0f B/s, first chunk: %v)%s\n",
				ColorGray, agentName, elapsed.Round(time.Millisecond),
				charCount, throughput, timeToFirstChunk.Round(time.Millisecond), ColorReset)
			return nil
		}

		if ctx.Err() == context.Canceled {
			return fmt.Errorf("%s: operation canceled", agentName)
		}

		if errors.Is(err, context.DeadlineExceeded) {
			log.Printf("%s⚠️ %s timeout after %v (attempt %d/%d), retrying...%s\n", ColorYel, agentName, elapsed.Round(time.Millisecond), attempt, DefaultRetryAttempts, ColorReset)
		} else {
			log.Printf("%s⚠️ %s error after %v (attempt %d/%d): %v%s\n", ColorYel, agentName, elapsed.Round(time.Millisecond), attempt, DefaultRetryAttempts, err, ColorReset)
		}

		if attempt < DefaultRetryAttempts {
			time.Sleep(RetryDelay)
		}
	}

	return fmt.Errorf("%s: failed after %d attempts", agentName, DefaultRetryAttempts)
}

func (o *Orchestrator) HandleWorkflow(ctx context.Context, input string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	select {
	case <-ctx.Done():
		log.Printf("%s⚠️ Workflow canceled during initialization%s\n", ColorYel, ColorReset)
		return
	default:
	}

	// STEP 1: Send to Gemini for Planning
	fmt.Printf("\n%s%s 🧠 Planning...%s\n", ColorCyan, ColorBold, ColorReset)
	activeAgent = ""

	planPrompt := "Plan: " + input + "\n" +
		"Create file: implementation_plan.md\n" +
		"DO NOT implement code - only plan.\n" +
		"Keep plan brief and actionable."

	planStart := time.Now()
	if err := promptWithRetry(ctx, o.Copilot.Conn, o.Copilot.SessionID, planPrompt, "Gemini (Planning)", o.Copilot.Client); err != nil {
		log.Printf("%s❌ Gemini planning failed: %v%s\n", ColorRed, err, ColorReset)
		return
	}
	log.Printf("%s⏱️ Planning phase took %v%s\n", ColorGray, time.Since(planStart).Round(time.Millisecond), ColorReset)

	fmt.Println()

	for i := 0; i < 3; i++ {
		select {
		case <-ctx.Done():
			log.Printf("%s⚠️ Workflow canceled during iteration %d%s\n", ColorYel, i+1, ColorReset)
			return
		default:
		}

		// STEP 2: Extract code task and send to Cerebras
		fmt.Printf("\n%s%s ⚡ Coding (attempt %d/3)...%s\n", ColorMag, ColorBold, i+1, ColorReset)
		activeAgent = ""

		codePrompt := "Read 'implementation_plan.md' created by the planner. Implement the plan exactly as described."

		codingStart := time.Now()
		if err := promptWithRetry(ctx, o.Cerebras.Conn, o.Cerebras.SessionID, codePrompt, "Cerebras (Coding)", o.Cerebras.Client); err != nil {
			log.Printf("%s❌ Cerebras generation failed: %v%s\n", ColorRed, err, ColorReset)
			return
		}
		log.Printf("%s⏱️ Coding phase took %v%s\n", ColorGray, time.Since(codingStart).Round(time.Millisecond), ColorReset)

		fmt.Println()

		// STEP 3: Automatic Review Loop
		fmt.Printf("\n%s%s 🧐 Reviewing...%s\n", ColorCyan, ColorBold, ColorReset)
		activeAgent = ""

		o.Copilot.Client.mu.Lock()
		o.Copilot.Client.lastText = ""
		o.Copilot.Client.mu.Unlock()

		reviewPrompt := "Review the code generated. " +
			"If there are issues, describe them and say 'FIX_NEEDED'. " +
			"If everything is correct, say 'SUCCESS'."

		reviewStart := time.Now()
		if err := promptWithRetry(ctx, o.Copilot.Conn, o.Copilot.SessionID, reviewPrompt, "Gemini (Review)", o.Copilot.Client); err != nil {
			log.Printf("%s❌ Gemini review failed: %v%s\n", ColorRed, err, ColorReset)
			return
		}
		log.Printf("%s⏱️ Review phase took %v%s\n", ColorGray, time.Since(reviewStart).Round(time.Millisecond), ColorReset)

		o.Copilot.Client.mu.Lock()
		reviewText := o.Copilot.Client.lastText
		o.Copilot.Client.mu.Unlock()

		if !strings.Contains(reviewText, "FIX_NEEDED") {
			fmt.Printf("\n%s✅ Review successful!%s\n", ColorGreen, ColorReset)
			break
		}

		fmt.Printf("\n%s⚠️ Review failed%s: %s\nUpdating implementation_plan.md with feedback...\n", ColorRed, ColorReset, reviewText)
		activeAgent = ""

		// Update the plan with feedback
		updatePrompt := "Based on your review, update 'implementation_plan.md' to address the issues found: " + reviewText

		if err := promptWithRetry(ctx, o.Copilot.Conn, o.Copilot.SessionID, updatePrompt, "Gemini (Plan Update)", o.Copilot.Client); err != nil {
			log.Printf("%s❌ Failed to update plan: %v%s\n", ColorRed, err, ColorReset)
			return
		}
	}
}
