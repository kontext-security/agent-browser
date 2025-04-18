# Agent Browser

This repository contains the source code for the Agent Browser.

### Quickstart
install on mac and linux using [homebrew](https://brew.sh/):
```
brew tap cob-packages/homebrew-agent-browser
brew install cob-packages/agent-browser/agent-browser
agent-browser
```

install on windows using [scoop](https://scoop.sh/):
```
scoop bucket add https://github.com/cob-packages/scoop-agent-browser
scoop install agent-browser
agent-browser
```


## Project Structure

This project uses Go modules and follows a standard Go project layout:

* `/cmd`: Main application entry points.
* `/internal`: Private application code (not intended for import by other projects).
  * `/app`: Core application setup and Fx module wiring.
  * `/config`: Configuration loading and management.
  * `/log`: Logging setup and utilities.
  * `/mcp`: MCP abstraction and utilities.
  * `/services`: Core business logic implementations.
  * `/sync`: Sync daemon. (PLACEHOLDER)
  * `/updater`: Software update logic. (PLACEHOLDER)
  * `/web`: Web server related code.
    * `/handlers`: HTTP request handlers.
    * `/templates`: HTML templates (using `templ`).
* `/pkg`: Library code intended for external use (currently N/A).
* `/scripts`: Scripts in Bash, Python, etc., for complex actions in this repository.
* `/out`: Compiled binaries (ignored by git).

## Getting Started

### Prerequisites

1. **Go:** Ensure you have Go installed (version 1.21 or later recommended). You can download it from [https://go.dev/dl/](https://go.dev/dl/).
2. **Bash:** The setup script uses `bash` specific features.
3. **Environment Setup:** The setup script (`make setup`) will check if your `$GOPATH/bin` directory is in your `PATH` and provide instructions if it isn't. This directory is needed to run Go tools installed via `go install`.

    You can manually verify by running `go env GOPATH` and checking your shell's configuration (e.g., `.zshrc`, `.bashrc`). Example:
    ```bash
    export GOPATH="$(go env GOPATH)" # Or explicitly set, e.g., export GOPATH="$HOME/go"
    export PATH="$PATH:$GOPATH/bin"
    ```

### Installation & Setup

1. **Clone the repository:**

    ```
    git clone https://github.com/co-browser/agent-browser.git
    cd agent-browser
    ```

2. **Install Tools & Dependencies:** Run the setup command. This executes `scripts/setup.sh` which installs required Go tools (`templ`, `golangci-lint`) and checks your `PATH`.

    ```bash
    make setup
    ```

3. **Download Go Modules:**

    ```bash
    make tidy
    ```

### Running the Application

1. **Build and Run:**

    ```bash
    make run
    ```

    This will compile the application into the `out/` directory and start the server (defaulting to `localhost:8080`).

2. **Access the UI (Placeholder):** Open your browser to `http://localhost:8080/ui`.

## API Documentation

The backend server exposes a REST API for managing resources. When the server is running, you can access the documentation via:

*   **Interactive Documentation (Swagger UI):** `http://localhost:8080/api/docs`
*   **Raw OpenAPI Specification:** `http://localhost:8080/api/docs/openapi.yaml`

See [API.md](API.md) for additional details, such as importing the specification into tools like Postman.

## Development

### Common Makefile Targets

* `
