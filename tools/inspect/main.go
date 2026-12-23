// Command inspect lists the host imports and guest exports of a plugin wasm.
//
// It compiles the module (which validates it) without instantiating it, so the
// host libraries the panel provides do not need to be present. Useful to check
// that a build actually imports the modules it uses and exports its service:
// the panel only complains at load time otherwise.
package main

import (
	"context"
	"fmt"
	"os"
	"sort"

	"github.com/tetratelabs/wazero"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: inspect <plugin.wasm>")
		os.Exit(2)
	}

	wasm, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	ctx := context.Background()
	runtime := wazero.NewRuntime(ctx)
	defer runtime.Close(ctx)

	compiled, err := runtime.CompileModule(ctx, wasm)
	if err != nil {
		fmt.Fprintln(os.Stderr, "compile:", err)
		os.Exit(1)
	}

	imports := map[string][]string{}
	for _, fn := range compiled.ImportedFunctions() {
		module, name, _ := fn.Import()
		imports[module] = append(imports[module], name)
	}
	modules := make([]string, 0, len(imports))
	for module := range imports {
		modules = append(modules, module)
	}
	sort.Strings(modules)
	for _, module := range modules {
		names := imports[module]
		sort.Strings(names)
		fmt.Printf("import %-24s %d function(s), e.g. %s\n", module, len(names), names[0])
	}

	var exports []string
	for _, fn := range compiled.ExportedFunctions() {
		for _, name := range fn.ExportNames() {
			if name == "_initialize" || name == "_start" {
				continue
			}
			exports = append(exports, name)
		}
	}
	sort.Strings(exports)
	fmt.Printf("exports: %d\n", len(exports))
	for _, name := range exports {
		fmt.Println("  export", name)
	}

}
