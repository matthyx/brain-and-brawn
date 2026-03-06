# brain-and-brawn

A coding CLI orchestrator that combines the planning capabilities of **Copilot CLI (with Gemini 3 Pro)** for high-quality task planning and code review, with the speed of **Cerebras CLI (GLM 4.7)** for rapid code generation, all coordinated through the **Agent Communication Protocol (ACP)**.

## 🧠 The Concept

The orchestrator follows a "Brain + Brawn" architecture:

- **The Brain (Gemini 3 Pro)**: Analyzes requirements, creates detailed implementation plans, and reviews generated code for quality and correctness
- **The Brawn (Cerebras GLM 4.7)**: Rapidly implements code based on the detailed plans provided by the Brain

This separation of concerns allows you to:
- Get high-quality, well-thought-out plans
- Leverage the fastest available model for code generation
- Automatically review and iterate until the code meets quality standards

## 🚀 Features

- ✅ **Dual-Agent Orchestration**: Seamlessly coordinates between Copilot and Cerebras CLI agents
- ✅ **Automatic Review Loop**: Iterates up to 3 times to ensure code quality
- ✅ **Retry Logic**: Handles transient errors with configurable retry attempts
- ✅ **Graceful Shutdown**: Cleanly handles SIGINT/SIGTERM signals
- ✅ **Timeout Management**: Prevents hanging operations with configurable timeouts
- ✅ **Rich Terminal Output**: Color-coded output showing which agent is active
- ✅ **ACP Protocol Support**: Uses the standardized Agent Communication Protocol

## 📋 Prerequisites

- **Go 1.25.0+**: To build the application
- **Copilot CLI**: Install [copilot-cli](https://github.com/cline/cline)
  ```bash
  npm install -g @anthropic-ai/anthropic-ai-sdk
  # or follow installation instructions at https://github.com/cline/cline
  ```
- **Cerebras CLI**: Install [cerebras-cli](https://github.com/kevint-cerebras/cerebras-code-cli)
  ```bash
  # Follow installation instructions at https://github.com/kevint-cerebras/cerebras-code-cli
  ```

Make sure both CLIs support the ACP protocol:
- Copilot: `copilot --acp`
- Cerebras: `cerebras-cli acp`

## 🔧 Installation

### From Source

```bash
git clone https://github.com/matthyx/brain-and-brawn.git
cd brain-and-brawn
go build -o brain-and-brawn main.go
```

For installation to your PATH:

```bash
go install github.com/matthyx/brain-and-brawn@latest
# or manually
sudo mv brain-and-brawn /usr/local/bin/
```

### From Releases

Download the pre-compiled binary for your platform from the [Releases](https://github.com/matthyx/brain-and-brawn/releases) page.

## ⚙️ Configuration

The orchestrator uses the following default configuration:

- **Planning Model**: `gemini-3-pro-preview` (via Copilot CLI)
- **Coding Model**: `zai-glm-4.7` (via Cerebras CLI)
- **Max Retries**: 3 attempts per prompt
- **Timeout**: 5 minutes per operation
- **Retry Delay**: 2 seconds between attempts

To customize these values, modify the constants in `main.go`:

```go
const (
    DefaultTimeout       = 5 * time.Minute
    DefaultRetryAttempts = 3
    RetryDelay         = 2 * time.Second
)
```

## 📖 Usage

### Basic Usage

Start the orchestrator:

```bash
./brain-and-brawn
```

You'll see startup messages:

```
✅ Gemini Connected (protocol v1)
✅ Cerebras Connected (protocol v1)

🚀 Orchestrator Ready (Gemini + Cerebras)
Enter your prompt:
```

Now you can enter your task:

```
Enter your prompt: Add error handling to the login function

🧠 Gemini is planning...
[Gemini] I'll create a detailed implementation plan...

⚡ Cerebras is generating code (attempt 1/3)...
[Cerebras] Implementing the error handling...

🧐 Gemini is reviewing...
[Gemini] SUCCESS

✅ Review successful!
```

### Example Workflows

**1. Add a Feature**

```
Enter your prompt: Add user authentication using OAuth2
```

**2. Fix a Bug**

```
Enter your prompt: Fix the memory leak in the data processing loop
```

**3. Refactor Code**

```
Enter your prompt: Refactor the user service to use dependency injection
```

**4. Generate Tests**

```
Enter your prompt: Write comprehensive unit tests for the payment module
```

## 🎯 How It Works

The orchestrator follows a three-step workflow:

```
┌─────────────────────────────────────────────────────────────┐
│                     1. Planning Phase                        │
│ Gemini analyzes the task and creates implementation_plan.md   │
└─────────────────────────────────────────────────────────────┘
                              ↓
┌─────────────────────────────────────────────────────────────┐
│                      2. Coding Phase                         │
│  Cerebras reads the plan and implements the code            │
└─────────────────────────────────────────────────────────────┘
                              ↓
┌─────────────────────────────────────────────────────────────┐
│                     3. Review Phase                          │
│  Gemini reviews the code and provides feedback               │
│     ┌─────────┐                                              │
│     │ Issues? │──YES──> Update plan and retry (max 3x)      │
│     └────┬────┘                                              │
│       NO │                                                  │
│          ↓                                                  │
│     ✅ SUCCESS                                              │
└─────────────────────────────────────────────────────────────┘
```

## 🛠️ Development

### Running Tests

```bash
# Run all tests
go test ./...

# Run with coverage
go test -cover ./...

# Run specific test
go test -v -run TestConcurrentPromptRecording ./...

# Run benchmarks
go test -bench=. -benchmem ./...
```

### Building

```bash
# Build for current platform
go build -o brain-and-brawn main.go

# Build for all platforms (requires GoReleaser)
goreleaser build --clean

# Cross-compile manually
GOOS=linux GOARCH=amd64 go build -o brain-and-brawn-linux-amd64 main.go
GOOS=darwin GOARCH=amd64 go build -o brain-and-brawn-darwin-amd64 main.go
GOOS=windows GOARCH=amd64 go build -o brain-and-brawn-windows-amd64.exe main.go
```

### Linting

```bash
# Install golangci-lint
curl -sSfL https://raw.githubusercontent.com/golangci/golangci-lint/master/install.sh | sh -s -- -b $(go env GOPATH)/bin

# Run linter
golangci-lint run
```

## 📁 Project Structure

```
brain-and-brawn/
├── main.go                 # Main application logic
├── main_test.go           # Unit tests
├── integration_test.go    # Integration tests (skeleton)
├── acp-go-local/          # Local fork of ACP library
│   ├── acp.go            # Core ACP protocol
│   ├── client.go         # ACP client implementation
│   ├── agent.go          # ACP agent implementation
│   └── ...              # Other ACP components
├── .github/
│   └── workflows/        # CI/CD workflows
├── README.md             # This file
├── AGENT.md              # Technical context for autonomous agents
├── ARCHITECTURE.md       # Architecture documentation
├── USAGE.md              # Detailed usage examples
└── go.mod                # Go module definition
```

## 🐛 Troubleshooting

### "Failed to start Copilot" or "Failed to start Cerebras"

- Ensure both CLIs are installed and in your PATH
- Verify they support ACP mode: `copilot --help` and `cerebras-cli --help`
- Check your API keys are configured correctly for each CLI

### "Timeout after 30s" during initialization

- The agent CLI might be slow to start (cold start)
- Check if there are authentication or network issues
- Increase the timeout in `startAgent()` function

### "Connection error for [agent]"

- Check agent CLI logs for errors
- Ensure the ACP protocol versions are compatible
- Try restarting the agents manually to clear stuck sessions

### Review loop fails repeatedly

- The plan might be unclear or ambiguous
- Check `implementation_plan.md` for issues
- Try breaking down complex tasks into smaller, clearer prompts

## 🤝 Contributing

Contributions are welcome! Please:

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/amazing-feature`)
3. Commit your changes (`git commit -m 'Add amazing feature'`)
4. Push to the branch (`git push origin feature/amazing-feature`)
5. Open a Pull Request

## 📄 License

This project is licensed under the MIT License - see the LICENSE file for details.

## 🙏 Acknowledgments

- [ACP Protocol](https://github.com/anthropics/anthropic-ai-sdk) - Agent Communication Protocol
- [Copilot CLI](https://github.com/cline/cline) - AI-powered coding assistant
- [Cerebras CLI](https://github.com/kevint-cerebras/cerebras-code-cli) - High-speed AI coding assistant
- [acp-go-sdk](https://github.com/coder/acp-go-sdk) - Official Go SDK for ACP

## 📚 Additional Documentation

- [ARCHITECTURE.md](ARCHITECTURE.md) - Detailed architecture and design
- [USAGE.md](USAGE.md) - Comprehensive usage examples and patterns

---

**Built with ❤️ by [@matthyx](https://github.com/matthyx)**