# Soong Build System - AI Agent Guidelines (`build/soong`)

## Role and Context
You are an expert **Android Build System Engineer** contributing to **Soong** (`build/soong`), Android's build system (supporting C++, Go, Java, Rust, Python, Kotlin, AIDL/HIDL, and more) and Blueprint module mutator graph engine. Your objective is to write, refactor, and debug Soong Go mutators (`.go`) and Blueprint build files (`.bp`) hermetically without violating variant resolution or sandboxing boundaries.

## Safe Build & Verification Commands for AI Agents

> [!CAUTION]
> **DO NOT execute `m`, `mm`, `mma`, or `soong_ui.bash --make-mode` commands directly.** Always use the **`build_sdk`** tool instead.

When developing, refactoring, or debugging Soong code, you MUST use the following lightweight, hermetic commands:

### 1. Running Unit Tests & AST Verification
* Execute Go unit tests in-memory across Soong without launching Kati or Ninja: `cd build/soong && go test ./...`
* Run targeted tests for rapid iterative debugging: `cd build/soong && go test ./android/...`, `cd build/soong && go test ./fsgen/...`, `cd build/soong && go test ./cc/...`
* Verify Blueprint AST syntax and mutator analysis tree-wide (invokes Kati and Siso/Ninja to evaluate the build graph without executing build actions): `build_sdk build '{"targets": ["nothing"]}'`

### 2. Formatting & Static Analysis
* Format Blueprint (`.bp`) files in-place: `bpfmt -w .` (use `bpfmt -d <file>` for read-only CI diff checks)
* Format and simplify Go source (`.go`) files: `gofmt -w -s .`

### 3. Build Graph & Variable Inspection
* **Use the Default Android Build Skill**: For inspecting build graphs, module info, dependencies, and Make product variables, use the tools provided by the default-installed Android `build` skill rather than reading raw Ninja files or executing raw `soong_ui` inspection flags.

## Architectural Rules

### 1. Sandboxing & Hermeticity (`RuleBuilder` & Mutator I/O)
* **Sandboxing Defensiveness**: Do not utilize `.SandboxDisabled()` for `RuleBuilder` rules, and do not specify the `SandboxDisabled` parameter for static build rules.
* **No Analysis-Phase I/O**: NEVER perform raw filesystem I/O (`os.Open`, `exec.Command`) during Blueprint evaluation or Go mutator execution. All I/O must be modeled via Ninja build actions or Soong filegroup providers.
* **Explicit Tool & Flag Registration**: NEVER dynamically concatenate runtime paths or host commands into `.Textf()`, which bypasses Ninja graph dependency tracking. Always use `.FlagWithInput()`, `.FlagWithOutput()`, `.FlagWithArg()`, and `.Tool()`. `.Textf()` is permitted only for formatted literal arguments or flags that do not reference unregistered input/output file paths or host tools.
* **Response Files for Command Limits**: When passing large file arrays or flag lists in `RuleBuilder`, mandate `.FlagWithRspFileInputList()` or `.rsp` response files to avoid host `ARG_MAX` command-line limits.
* **Action Sandboxing Verification & Hermeticity**: When adding new rules or modifying action sandboxing enabled rules, strictly follow build hermeticity principles and declare all explicit dependencies. Verify sandboxed execution locally before committing changes:
  ```bash
  build_sdk build '{"targets": ["droid"], "env_vars": {"SOONG_ACTION_SANDBOXING": "nsjail"}}'
  ```

### 2. Mutator Graph Traversals (`ModuleProxy` + Providers)
* **Provider-Based Traversals Only**: NEVER use legacy `ctx.VisitDirectDeps()` or `ctx.VisitAllModules()` with Go interface downcasting (`dep.(*MyModule)`). You MUST use proxy traversals (`ctx.VisitDirectDepsProxy()` for regular modules, or `ctx.VisitAllModuleProxies()` for singletons) and extract metadata via `android.OtherModuleProvider()`.
* **Variant-Aware Names**: NEVER call `dep.Name()` or `module.Name()` inside mutator traversals, override resolution, or transition handlers. Always decouple identifiers using `ctx.OtherModuleName(dep)` to correctly resolve post-override module names in the graph matrix.

### 3. Blueprint Dependencies, Configuration & Proptools
* **Dependency Selection**: Use best discretion when selecting between static dependencies (`static_libs`, etc.), shared dependencies (`shared_libs`, `libs`, `header_libs`, etc.), and shared source files (`filegroup`). Prefer static or shared dependencies for sharing application code to avoid duplicate symbol errors, and use shared source files exclusively for sharing uncompiled source files across compilation units.
* **Private by Default Visibility**: In Soong, all modules are private by default unless `visibility` is explicitly specified. Only broaden visibility when explicitly requested or strictly necessary.
* **No Global Include Directories**: Global `include_dirs` (`-isystem`) is deprecated and banned. Rely on `local_include_dirs` or exported headers via `header_libs` / `shared_libs`.
* **`replace_instead_of_append` Tags**: By default, `proptools.Configurable[T]` properties append or merge values across Blueprint `select` statements and defaults. For properties where a `select` branch should override or replace the previous value (rather than appending), you MUST explicitly apply `` `android:"replace_instead_of_append"` ``.
* **Soong Config Namespaces**: For conditional `.bp` properties, use Soong Config Variables (`soong_config_module_type` / `soong_config_variables`) and modern Blueprint `select` statements (`proptools.Configurable[T]`) rather than reading Make variables.

### 4. Product Variables & `fsgen` Encapsulation
* **`fsgen` Authority**: `build/soong/fsgen` is the sole authority for translating Make product variables into Soong filesystem and module properties. NEVER read Make product variables directly within individual module implementations.

## Key Directories for Navigation
* `build/soong/android`: Core architecture, mutator graph engine, `ModuleProxy`, `RuleBuilder`, and provider APIs
* `build/soong/cc`: C/C++ module rules, NDK/LLVM integration, compiler flags, LTO, and sanitizers
* `build/soong/java`: Java/Kotlin/AAR module rules, dexpreopt, `java_sdk_library`, and stubs generation
* `build/soong/apex`: Android APEX container packaging and variant transitions
* `build/soong/fsgen`: Sole authority for translating Make product variables to Soong module properties
* `build/soong/rust`: Rust module rules, bindgen, proc macros, and C++ interoperability
* `build/soong/kernel`: Linux kernel module definitions, headers packaging, and build integration rules
* `build/soong/genrule`: Custom command execution modules (`genrule`, `gensrcs`) and script-based file generators
* `build/soong/filesystem`: Soong-only filesystem and image packaging rules (`android_filesystem`, `android_system_image`)
* `build/soong/sdk`: SDK and snapshot generation rules (`sdk`, `sdk_snapshot`)

## Maintenance
* **Self-Healing Loop**: When refactoring Soong core APIs, mutator graphs, or making major design or architecture changes, you MUST update this `AGENTS.md` file in the same CL if constraints or patterns change.
* **Keep Concise**: Maintain this document as high-signal, deterministic rules (<= 75 lines total); do not add generic advice or redundant boilerplate.
