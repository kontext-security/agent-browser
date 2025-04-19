# Agent Browser

<div align="center">

![Version](https://img.shields.io/github/v/release/co-browser/agent-browser?label=version)
![License](https://img.shields.io/badge/license-MIT-green)
[![macOS](https://img.shields.io/badge/macOS-supported-success)](https://github.com/co-browser/agent-browser/releases)
[![Windows](https://img.shields.io/badge/Windows-supported-success)](https://github.com/co-browser/agent-browser/releases)
[![Linux](https://img.shields.io/badge/Linux-supported-success)](https://github.com/co-browser/agent-browser/releases)
[![Twitter URL](https://img.shields.io/twitter/url/https/twitter.com/cobrowser.svg?style=social&label=Follow%20%40cobrowser)](https://x.com/cobrowser)

**Connect all your MCP clients to a single endpoint that manages all your MCP servers**

[Installation](#installation) •
[Client Integration](#client-integration) •
[API Documentation](#api-documentation) •
[Development](#development)

</div>

---

## Overview

Agent Browser eliminates the need to configure each MCP server in every client. Connect your clients once to Agent Browser, and it will manage all your Server-Sent Events (SSE) MCP servers for you.

<div align="center">
<table>
  <tr>
    <th align="center">Without Agent Browser</th>
    <th align="center">With Agent Browser</th>
  </tr>
  <tr>
    <td valign="top" style="border-left: 4px solid #d9534f; padding-left: 15px;">
      <ul style="list-style-type: none; padding-left: 0;">
        <li>✓ Add new server in Cursor</li>
        <li>✓ Add new server in Windsurf Client</li>
        <li>✓ Add new server in Claude Client</li>
        <li>✓ Repeat for each additional client</li>
        <li>✓ Update all clients when server changes</li>
      </ul>
    </td>
    <td valign="top" style="border-left: 4px solid #5cb85c; padding-left: 15px;">
      <ul style="list-style-type: none; padding-left: 0;">
        <li>✓ Add new server once in Agent Browser UI</li>
        <li>✓ Update once in Agent Browser when server changes</li>
      </ul>
    </td>
  </tr>
</table>
</div>

## Usage

Access the web UI at [http://localhost:8080/ui/](http://localhost:8080/ui/) to:

- **View** connection status of your MCP servers
- **Add** new MCP server connections
- **Remove** existing connections
- **Monitor** connection health in real-time

---

## Installation

### Package Managers

**macOS and Linux**
```bash
brew tap cob-packages/homebrew-agent-browser
brew install cob-packages/agent-browser/agent-browser
agent-browser
```

**Windows**
```bash
scoop bucket add agent-browser https://github.com/cob-packages/scoop-agent-browser
scoop install agent-browser
agent-browser
```

<details>
<summary><b>Direct Download</b></summary>
<br>

You can also download the latest release directly from [GitHub Releases](https://github.com/co-browser/agent-browser/releases):

| Platform | Architecture | Download |
|----------|--------------|----------|
| macOS | Intel (x86_64) | `agent-browser-[version]-darwin-amd64.tar.gz` |
| macOS | Apple Silicon (M1/M2) | `agent-browser-[version]-darwin-arm64.tar.gz` |
| Linux | x86_64 (64-bit) | `agent-browser-[version]-linux-amd64.tar.gz` |
| Linux | ARM 64-bit | `agent-browser-[version]-linux-arm64.tar.gz` |
| Linux | ARM 32-bit | `agent-browser-[version]-linux-arm7.tar.gz` |
| Windows | 64-bit | `agent-browser-[version]-windows-amd64.zip` |
| Windows | 32-bit | `agent-browser-[version]-windows-386.zip` |
| Windows | ARM 64-bit | `agent-browser-[version]-windows-arm64.zip` |

> After downloading, extract the archive and run the executable.
</details>

---

## Client Integration

### Cursor

After installing and running Agent Browser, Cursor will automatically detect and connect to it. No additional configuration needed.

### Other MCP Clients

Add Agent Browser as an SSE endpoint in your MCP client configuration:

```json
{
  "Agent Browser": {
    "url": "http://localhost:8087/sse"
  }
}
```

Once your client is connected to Agent Browser, you can add or remove MCP servers without touching your client configurations.

---

## Project Structure

<details>
<summary><b>View Project Structure</b></summary>
<br>

```
/cmd             - Application entry points
/internal
  /app           - Core application setup with Fx
  /backend       - Database and persistence layer
  /config        - Configuration management
  /cursor        - Cursor integration
  /events        - Event bus for internal communication
  /log           - Logging utilities
  /mcp           - MCP server implementation
  /web           - Web server and UI
/scripts         - Build and utility scripts
/out             - Compiled binaries (git-ignored)
```
</details>

---

## API Documentation

The Agent Browser exposes a REST API for integration. For details on accessing the API documentation, using Swagger UI, or integrating with tools like Postman, see [API.md](API.md).

---

## Future Direction

We plan to expand Agent Browser to support additional protocols like A2A and ACP, alongside MCP.

```
      Client
         │
         ▼
   Agent Browser
    /    │    \
   /     │     \
  ▼      ▼      ▼
 MCP    A2A    ACP  ...
```

---

## Development

### Prerequisites
- Go 1.21 or later
- Bash (for setup scripts)

### Setup and Run

```bash
# Clone the repository
git clone https://github.com/co-browser/agent-browser.git
cd agent-browser

# Install development tools
make setup

# Build and run
make run
```

The application will be available at `http://localhost:8080`.

---

## Support

For issues or inquiries: [cobrowser.xyz](https://cobrowser.xyz)