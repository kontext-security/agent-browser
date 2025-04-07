# Agent Browser

This repository contains the source code for the Agent Browser.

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

    ```bash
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

## Development

### Common Makefile Targets

* `make setup`: Runs `scripts/setup.sh` to install/update necessary development tools (`templ`, `golangci-lint`) and check `PATH`.
* `make build`: Compile the application binary into `out/agent-browser`.
* `make run`: Build and run the application.
* `make generate`: Generate Go code from `.templ` files.
* `make test`: Run Go tests.
* `make fmt`: Format Go code (`gofmt`) and `.templ` files (`templ fmt`).
* `make tidy`: Tidy `go.mod` and `go.sum` files.
* `make lint`: Run the Go linter (`golangci-lint`).
* `make help`: Show all available targets.

## Continuous Integration

This project uses GitHub Actions for Continuous Integration (CI) and release automation. The workflows are defined in the `.github/workflows/` directory.

*   **Go CI (`go.yaml`):** This workflow runs on pushes and pull requests to the `main` and `develop` branches. It checks out the code, sets up Go, runs `make setup`, `make tidy`, formatting checks (`make fmt`), linting (`make lint`), tests (`make test`) and builds the project (`make build`) to ensure Go code quality and stability.

*   **MegaLinter (`mega-linter.yaml`):** This workflow runs on pushes and pull requests to the `main` branch. It utilizes [MegaLinter](https://megalinter.io/) to analyze the entire codebase using a wide range of linters for various languages and formats (including Go, YAML, Markdown, Shell scripts, etc.). This helps maintain consistent coding standards and identify potential issues across the whole project. Reports are uploaded as artifacts.

*   **Release (`release.yaml`):** This workflow runs only on pushes to the `main` branch. It uses [semantic-release](https://github.com/semantic-release/semantic-release) to automate version management and package publishing. Based on conventional commit messages, it determines the next version number, generates release notes, and creates a Git tag and GitHub release.
