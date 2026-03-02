package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"

	"github.com/ironpark/acp-go"
)

// LocalClient implements the acp.Client interface
type LocalClient struct {
	Name string
}

func (c *LocalClient) SessionUpdate(ctx context.Context, params *acp.SessionNotification) error {
	// Simple logging of updates
	if params.Update.IsAgentmessagechunk() {
		chunk := params.Update.GetAgentmessagechunk()
		if chunk.Content.IsText() {
			fmt.Printf("[%s] %s", c.Name, chunk.Content.GetText().Text)
		}
	} else if params.Update.IsPlan() {
		fmt.Printf("\n[%s] 📝 Updating plan...\n", c.Name)
	} else if params.Update.IsToolcall() {
		toolCall := params.Update.GetToolcall()
		fmt.Printf("\n[%s] 🛠️  Tool Call: %s (%s)\n", c.Name, toolCall.Title, toolCall.ToolCallId)
	} else if params.Update.IsToolcallupdate() {
		update := params.Update.GetToolcallupdate()
		if update.Status != nil {
			fmt.Printf("\n[%s] 🔧 Tool Update: %s -> %s\n", c.Name, update.ToolCallId, *update.Status)
		}
	}
	return nil
}

func (c *LocalClient) RequestPermission(ctx context.Context, params *acp.RequestPermissionRequest) (*acp.RequestPermissionResponse, error) {
	// Auto-approve for demo purposes, or implement interactive approval
	if len(params.Options) > 0 {
		return &acp.RequestPermissionResponse{
			Outcome: acp.NewRequestPermissionOutcomeSelected(params.Options[0].OptionId),
		}, nil
	}
	return nil, fmt.Errorf("no permission options provided")
}

func (c *LocalClient) ReadTextFile(ctx context.Context, params *acp.ReadTextFileRequest) (*acp.ReadTextFileResponse, error) {
	return nil, fmt.Errorf("not implemented")
}

func (c *LocalClient) WriteTextFile(ctx context.Context, params *acp.WriteTextFileRequest) error {
	return fmt.Errorf("not implemented")
}

func (c *LocalClient) CreateTerminal(ctx context.Context, params *acp.CreateTerminalRequest) (*acp.CreateTerminalResponse, error) {
	return nil, fmt.Errorf("not implemented")
}

func (c *LocalClient) TerminalOutput(ctx context.Context, params *acp.TerminalOutputRequest) (*acp.TerminalOutputResponse, error) {
	return nil, fmt.Errorf("not implemented")
}

func (c *LocalClient) ReleaseTerminal(ctx context.Context, params *acp.ReleaseTerminalRequest) error {
	return fmt.Errorf("not implemented")
}

func (c *LocalClient) WaitForTerminalExit(ctx context.Context, params *acp.WaitForTerminalExitRequest) (*acp.WaitForTerminalExitResponse, error) {
	return nil, fmt.Errorf("not implemented")
}

func (c *LocalClient) KillTerminalCommand(ctx context.Context, params *acp.KillTerminalCommandRequest) error {
	return fmt.Errorf("not implemented")
}

type AgentConnection struct {
	Conn      *acp.ClientSideConnection
	SessionID acp.SessionId
	Cmd       *exec.Cmd
}

type Orchestrator struct {
	Copilot  *AgentConnection
	Cerebras *AgentConnection
}

func startAgent(ctx context.Context, name string, cmd *exec.Cmd) (*AgentConnection, error) {
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to get stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to get stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start command: %w", err)
	}

	client := &LocalClient{Name: name}
	conn := acp.NewClientSideConnection(client, stdin, stdout)

	go func() {
		if err := conn.Start(ctx); err != nil {
			log.Printf("Connection error for %s: %v", name, err)
		}
	}()

	// Initialize
	initResult, err := conn.Initialize(ctx, &acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersion(acp.CurrentProtocolVersion),
		ClientCapabilities: &acp.ClientCapabilities{
			Fs: &acp.FileSystemCapability{
				ReadTextFile:  false,
				WriteTextFile: false,
			},
			Terminal: false,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to initialize %s: %w", name, err)
	}
	fmt.Printf("✅ %s Connected (protocol v%d)\n", name, initResult.ProtocolVersion)

	// Create Session
	cwd, _ := os.Getwd()
	sessionResult, err := conn.NewSession(ctx, &acp.NewSessionRequest{
		Cwd:        cwd,
		McpServers: []acp.McpServer{},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create session for %s: %w", name, err)
	}

	return &AgentConnection{
		Conn:      conn,
		SessionID: sessionResult.SessionId,
		Cmd:       cmd,
	}, nil
}

func main() {
	ctx := context.Background()

	// 1. Spawn Copilot (The Brain)
	// Using --model claude-3-5-sonnet for faster planning than gemini-3-pro
	// Or even haiku if available. 
	// The delay is mostly model inference time.
	cpCmd := exec.Command("copilot", "--acp", "--model", "claude-3-5-sonnet", "--yolo")
	cpConn, err := startAgent(ctx, "Copilot", cpCmd)
	if err != nil {
		log.Fatalf("Failed to start Copilot: %v", err)
	}
	defer cpConn.Cmd.Process.Kill()

	// 2. Spawn Cerebras (The Brawn)
	// Cerebras is known for speed, make sure we use the fastest available model.
	// Assuming cerebras-cli uses Llama 3.1 70B by default which is fast.
	cbCmd := exec.Command("cerebras-cli", "acp")
	cbConn, err := startAgent(ctx, "Cerebras", cbCmd)
	if err != nil {
		log.Fatalf("Failed to start Cerebras: %v", err)
	}
	defer cbConn.Cmd.Process.Kill()

	orch := &Orchestrator{
		Copilot:  cpConn,
		Cerebras: cbConn,
	}

	fmt.Println("🚀 Orchestrator Ready (Gemini + Cerebras)")
	fmt.Println("Enter your prompt:")

	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		userInput := scanner.Text()
		orch.HandleWorkflow(ctx, userInput)
		fmt.Println("\nEnter your prompt:")
	}
}

func (o *Orchestrator) HandleWorkflow(ctx context.Context, input string) {
	// STEP 1: Send to Gemini for Planning
	fmt.Println("🧠 Gemini is planning...")
	// Use non-streaming for faster result if possible, or just accept that reasoning takes time.
	// The slowness is likely due to the "thought process" of the models and the network latency.
	// But we can optimize by NOT asking for a full conversation history every time.
	// The sessionPrompt stores history.
	
	planResult, err := o.Copilot.Conn.Prompt(ctx, &acp.PromptRequest{
		SessionId: o.Copilot.SessionID,
		Prompt: []acp.ContentBlock{
			acp.NewContentBlockText("Plan this task: " + input + ". \n" +
				"Keep it simple and concise. " +
				"IMPORTANT: Do NOT implement any code changes. " +
				"Only create a detailed implementation plan in a file named 'implementation_plan.md'."),
		},
	})
	if err != nil {
		log.Printf("Gemini planning failed: %v", err)
		return
	}

	fmt.Printf("\nGemini finished planning with reason: %s\n", planResult.StopReason)

	// STEP 2: Extract code task and send to Cerebras
	fmt.Println("⚡ Cerebras is generating code...")
	codeResult, err := o.Cerebras.Conn.Prompt(ctx, &acp.PromptRequest{
		SessionId: o.Cerebras.SessionID,
		Prompt: []acp.ContentBlock{
			acp.NewContentBlockText("Read 'implementation_plan.md' created by the planner. Implement the plan exactly as described."),
		},
	})
	if err != nil {
		log.Printf("Cerebras generation failed: %v", err)
		return
	}
	fmt.Printf("\nCerebras finished with reason: %s\n", codeResult.StopReason)

	// STEP 3: Automatic Review Loop
	fmt.Println("🧐 Gemini is reviewing...")
	reviewResult, err := o.Copilot.Conn.Prompt(ctx, &acp.PromptRequest{
		SessionId: o.Copilot.SessionID,
		Prompt: []acp.ContentBlock{
			acp.NewContentBlockText("Review the code generated."),
		},
	})
	if err != nil {
		log.Printf("Gemini review failed: %v", err)
		return
	}
	fmt.Printf("\nGemini review finished with reason: %s\n", reviewResult.StopReason)
}
