# Android Build AI SDK

A pure Python SDK providing a stateless CLI interface for AI Agents to interact with the Android Build System and its tools (Soong, Ninja, aconfig, etc.).

## Features

- **Stateless Environment Management**: Automatically captures and uses target configuration variables from the environment (`TARGET_PRODUCT`, `TARGET_RELEASE`, `TARGET_BUILD_VARIANT`). No manual environment sourcing required when running in a lunched shell.
- **CLI & Structured JSON Output**: Supports command-line tool execution with structured JSON outputs and streaming progress notifications.
- **Structured Build Outcomes**: Build results (including compilation failures) are returned as data objects rather than exceptions, allowing the Agent to programmatically analyze logs and exit codes.
- **Dynamic Tool Discovery**: The tool list is generated at runtime from a central registry. Adding new build system capabilities is as simple as defining a new function and registering it with a decorator.
- **Isolated Testing**: Unit tests run using mocks and temporary `OUT_DIR` redirection to avoid workspace pollution.
- **No External Dependencies**: Uses only the Python standard library.

## Project Structure

```text
android_build/
├── api/                # Layer 1: Core Build System APIs
│   ├── build.py        # Build execution, progress parsing, and structured log analysis
│   ├── config.py       # Build variables and aconfig queries
│   ├── env.py          # Environment snapshotting and BuildContext
│   ├── module.py       # module-info.json parsing and cache management
│   └── ninja.py        # Ninja graph queries, dependency analysis, and command retrieval
├── interface/          # Layer 2: CLI Interface
│   ├── cli.py          # Unified entry point
│   ├── registry.py     # Tool registration and discovery logic
│   └── schema.py       # Auto-generation of JSON schemas from dataclasses
├── tests/              # Isolated Unit Tests
└── run_tests.sh        # Test execution script
```

## Usage

### Command Line Interface

Execute tools directly via `cli.py` (or the `build_sdk` / `build_sdk_bin` wrapper) by passing a JSON argument payload:

```bash
# Display help and available commands
python3 interface/cli.py --help

# Run a build target
python3 interface/cli.py build '{"targets": ["nothing"]}'

# Inspect a Soong module
python3 interface/cli.py module_info '{"module_name": "SystemUI"}'

# Stream a live progress bar on the console
python3 interface/cli.py peek-progress --watch
```

## Development & Testing

To run the full suite of isolated unit tests:

```bash
source build/envsetup.sh && lunch <lunch product> && atest -c build_sdk_lib_test
```
