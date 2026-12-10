package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type apiRoute struct {
	Method string
	Path   string
}

func (r apiRoute) String() string {
	return r.Method + " " + r.Path
}

func TestCLIRouteCoverageAgainstAPISource(t *testing.T) {
	routes := collectAPIRoutesFromSource(t)
	require.Greater(t, len(routes), 50, "route source parser should see the API route table")
	knownCommands := collectKnownCLICommandPaths(t)
	documentedCommands := collectDocumentedCLICommandPaths(t, knownCommands, readCLIReference(t))

	var missing []string
	var undocumented []string
	seen := make(map[apiRoute]bool, len(routes))
	for _, route := range routes {
		require.Falsef(t, seen[route], "duplicate API route discovered: %s", route.String())
		seen[route] = true

		command, ok := cliCommandForRoute(route)
		if !ok {
			missing = append(missing, route.String())
			continue
		}
		if command == "" {
			continue
		}
		if !documentedCommands[command] {
			undocumented = append(undocumented, fmt.Sprintf("%s -> %s", route.String(), command))
		}
	}

	sort.Strings(missing)
	sort.Strings(undocumented)
	require.Empty(t, missing, "API routes without CLI coverage")
	require.Empty(t, undocumented, "CLI-covered API routes missing from docs/CLI.md")
}

func TestCLIReferenceExamplesUseKnownCommandPaths(t *testing.T) {
	knownCommands := collectKnownCLICommandPaths(t)
	documentedCommands := collectDocumentedCLICommandPaths(t, knownCommands, readCLIReference(t))
	require.Greater(t, len(documentedCommands), 50, "CLI guide should include broad command examples")
}

func TestKnownCLICommandPathsAreDocumented(t *testing.T) {
	knownCommands := collectKnownCLICommandPaths(t)
	documentedCommands := collectDocumentedCLICommandPaths(t, knownCommands, readCLIReference(t))

	var undocumented []string
	for command := range knownCommands {
		if !documentedCommands[command] {
			undocumented = append(undocumented, command)
		}
	}
	sort.Strings(undocumented)
	require.Empty(t, undocumented, "known CLI commands missing from docs/CLI.md")
}

func TestCLIUsageListsKnownCommandPaths(t *testing.T) {
	knownCommands := collectKnownCLICommandPaths(t)
	usageCommands := collectCLIUsageCommandPaths(t, knownCommands)

	var missing []string
	for command := range knownCommands {
		if !usageCommands[command] {
			missing = append(missing, command)
		}
	}
	sort.Strings(missing)
	require.Empty(t, missing, "known CLI commands missing from oa help")
}

func TestImplementedCLIFlagSetsAreCovered(t *testing.T) {
	knownCommands := collectKnownCLICommandPaths(t)
	documentedCommands := collectDocumentedCLICommandPaths(t, knownCommands, readCLIReference(t))
	usageCommands := collectCLIUsageCommandPaths(t, knownCommands)

	var unknown []string
	var undocumented []string
	var missingUsage []string
	for command := range collectImplementedCLIFlagSetCommands(t) {
		if !knownCommands[command] {
			unknown = append(unknown, command)
			continue
		}
		if !documentedCommands[command] {
			undocumented = append(undocumented, command)
		}
		if !usageCommands[command] {
			missingUsage = append(missingUsage, command)
		}
	}

	sort.Strings(unknown)
	sort.Strings(undocumented)
	sort.Strings(missingUsage)
	require.Empty(t, unknown, "implemented CLI flag sets missing from known command coverage")
	require.Empty(t, undocumented, "implemented CLI flag sets missing from docs/CLI.md")
	require.Empty(t, missingUsage, "implemented CLI flag sets missing from oa help")
}

func TestKnownCLICommandPathsHaveFunctionalTests(t *testing.T) {
	knownCommands := collectKnownCLICommandPaths(t)
	testedCommands := collectFunctionallyTestedCLICommandPaths(t, knownCommands)

	var untested []string
	for command := range knownCommands {
		if !testedCommands[command] {
			untested = append(untested, command)
		}
	}
	sort.Strings(untested)
	require.Empty(t, untested, "known CLI commands missing app.run coverage in cli_commands_test.go")
}

func TestAPIBoundCLICommandsHaveHTTPContractTests(t *testing.T) {
	contracts := collectCLITestHTTPRouteContracts(t)
	require.Greater(t, len(contracts), 50, "CLI command tests should exercise broad HTTP method/path contracts")

	var missing []string
	for _, route := range collectAPIRoutesFromSource(t) {
		command, ok := cliCommandForRoute(route)
		if !ok || command == "" {
			continue
		}
		if !hasHTTPRouteContract(contracts, route) {
			missing = append(missing, fmt.Sprintf("%s -> %s", route.String(), command))
		}
	}
	sort.Strings(missing)
	require.Empty(t, missing, "API-backed CLI commands missing HTTP method/path mock contracts in cli_commands_test.go")
}

func collectAPIRoutesFromSource(t *testing.T) []apiRoute {
	t.Helper()

	sourcePath := filepath.Join("..", "api", "main.go")
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, sourcePath, nil, 0)
	require.NoError(t, err)

	var routes []apiRoute
	var walkBlock func(block *ast.BlockStmt, prefixes []string)
	walkBlock = func(block *ast.BlockStmt, prefixes []string) {
		if block == nil {
			return
		}
		for _, stmt := range block.List {
			exprStmt, ok := stmt.(*ast.ExprStmt)
			if !ok {
				continue
			}
			call, ok := exprStmt.X.(*ast.CallExpr)
			if !ok {
				continue
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				continue
			}

			switch selector.Sel.Name {
			case "Route":
				require.GreaterOrEqual(t, len(call.Args), 2)
				prefix := mustStringArg(t, call.Args[0])
				funcLit, ok := call.Args[1].(*ast.FuncLit)
				require.True(t, ok, "expected func literal in Route call")
				walkBlock(funcLit.Body, append(prefixes, prefix))
			case "Group":
				require.GreaterOrEqual(t, len(call.Args), 1)
				funcLit, ok := call.Args[0].(*ast.FuncLit)
				require.True(t, ok, "expected func literal in Group call")
				walkBlock(funcLit.Body, prefixes)
			case "Get", "Post", "Put", "Delete", "Patch":
				require.GreaterOrEqual(t, len(call.Args), 1)
				routes = append(routes, apiRoute{
					Method: strings.ToUpper(selector.Sel.Name),
					Path:   joinRoutePath(prefixes, mustStringArg(t, call.Args[0])),
				})
			}
		}
	}

	for _, decl := range file.Decls {
		funcDecl, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		walkBlock(funcDecl.Body, nil)
	}

	for _, name := range []string{"handlers_agent_members.go", "handlers_agent_runs.go", "handlers_agent_work.go"} {
		source, err := parser.ParseFile(fileSet, filepath.Join("..", "api", name), nil, 0)
		require.NoError(t, err)
		for _, decl := range source.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok {
				switch fn.Name.Name {
				case "registerAgentTaskRoutes", "registerAgentRunnerRoutes":
					walkBlock(fn.Body, []string{"/api/v1"})
				default:
					if name != "handlers_agent_work.go" {
						walkBlock(fn.Body, []string{"/api/v1", "/tenants/{tenantID}"})
					}
				}
			}
		}
	}

	if cliFinanceEdition {
		routes = append(routes, collectFinanceCLIRoutes(t, fileSet)...)
	}

	sort.Slice(routes, func(i, j int) bool {
		return routes[i].String() < routes[j].String()
	})
	return routes
}

func collectFinanceCLIRoutes(t *testing.T, fileSet *token.FileSet) []apiRoute {
	t.Helper()
	var routes []apiRoute
	// Finance exposes a separate registration table. Check the commands ported to
	// oli against it while the rest of the module is migrated.
	finance, err := parser.ParseFile(fileSet, filepath.Join("..", "..", "ee", "finance", "module.go"), nil, 0)
	require.NoError(t, err)
	matched := map[apiRoute]bool{}
	ast.Inspect(finance, func(node ast.Node) bool {
		entry, ok := node.(*ast.CompositeLit)
		if !ok || len(entry.Elts) == 0 {
			return true
		}
		var route apiRoute
		for _, element := range entry.Elts {
			field, ok := element.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			name, ok := field.Key.(*ast.Ident)
			if !ok {
				continue
			}
			switch name.Name {
			case "Method":
				method, ok := field.Value.(*ast.SelectorExpr)
				if ok {
					route.Method = strings.ToUpper(strings.TrimPrefix(method.Sel.Name, "Method"))
				}
			case "Path":
				route.Path = mustStringArg(t, field.Value)
			}
		}
		if _, ok := financeCLICommands[route]; ok {
			matched[route] = true
			routes = append(routes, apiRoute{Method: route.Method, Path: "/api/v1/tenants/{tenantID}/modules/finance" + route.Path})
		}
		return true
	})
	for route := range financeCLICommands {
		require.Truef(t, matched[route], "Finance route missing from module: %s", route)
	}

	return routes
}

func collectImplementedCLIFlagSetCommands(t *testing.T) map[string]bool {
	t.Helper()

	fileSet := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	require.NotEmpty(t, files, "expected Go source files in cmd/oa")

	commands := map[string]bool{}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") || (!cliFinanceEdition && strings.HasSuffix(path, "_ee.go")) {
			continue
		}
		file, err := parser.ParseFile(fileSet, path, nil, 0)
		require.NoError(t, err)

		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "NewFlagSet" {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			command, err := strconv.Unquote(lit.Value)
			require.NoError(t, err)
			command = strings.TrimSpace(command)
			if command != "" {
				commands[command] = true
			}
			return true
		})
	}
	require.Greater(t, len(commands), 50, "implementation parser should see broad CLI flag set coverage")
	return commands
}

func visitCLIContractTests(t *testing.T, visit func(ast.Node) bool) {
	t.Helper()
	paths := []string{"cli_commands_test.go", "agent_runner_test.go"}
	if cliFinanceEdition {
		editionTests, err := filepath.Glob("*_ee_test.go")
		require.NoError(t, err)
		paths = append(paths, editionTests...)
	}
	for _, path := range paths {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		require.NoError(t, err)
		ast.Inspect(file, visit)
	}
}

func collectFunctionallyTestedCLICommandPaths(t *testing.T, knownCommands map[string]bool) map[string]bool {
	t.Helper()

	tested := map[string]bool{}
	visitCLIContractTests(t, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "run" {
			return true
		}
		composite, ok := call.Args[1].(*ast.CompositeLit)
		if !ok {
			return true
		}

		tokens := make([]string, 0, len(composite.Elts))
		for _, elt := range composite.Elts {
			lit, ok := elt.(*ast.BasicLit)
			if !ok {
				continue
			}
			token, err := strconv.Unquote(lit.Value)
			require.NoError(t, err)
			tokens = append(tokens, token)
		}
		command, ok := resolveKnownCLICommandPath(knownCommands, strings.Join(tokens, " "))
		if ok {
			tested[command] = true
		}
		return true
	})
	require.Greater(t, len(tested), 50, "functional test parser should see broad CLI app.run coverage")
	return tested
}

func collectCLITestHTTPRouteContracts(t *testing.T) []apiRoute {
	t.Helper()

	seen := map[apiRoute]bool{}
	var contracts []apiRoute
	addContracts := func(methods []string, paths []string) {
		for _, method := range methods {
			for _, path := range paths {
				route := apiRoute{Method: method, Path: path}
				if seen[route] {
					continue
				}
				seen[route] = true
				contracts = append(contracts, route)
			}
		}
	}

	visitCLIContractTests(t, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.BlockStmt:
			methods, paths := collectDirectHTTPAssertionConditions(t, typed.List)
			addContracts(methods, paths)
		case *ast.IfStmt:
			methods, paths := extractHTTPContractConditions(t, typed.Cond)
			bodyMethods, bodyPaths := collectDirectHTTPAssertionConditions(t, typed.Body.List)
			addContracts(append(methods, bodyMethods...), append(paths, bodyPaths...))
		case *ast.CaseClause:
			var methods []string
			var paths []string
			for _, expr := range typed.List {
				exprMethods, exprPaths := extractHTTPContractConditions(t, expr)
				methods = append(methods, exprMethods...)
				paths = append(paths, exprPaths...)
				if path, ok := routePathValue(t, expr); ok {
					paths = append(paths, path)
				}
			}
			bodyMethods, bodyPaths := collectDirectHTTPAssertionConditions(t, typed.Body)
			addContracts(append(methods, bodyMethods...), append(paths, bodyPaths...))
		}
		return true
	})

	sort.Slice(contracts, func(i, j int) bool {
		return contracts[i].String() < contracts[j].String()
	})
	return contracts
}

func collectDirectHTTPAssertionConditions(t *testing.T, statements []ast.Stmt) ([]string, []string) {
	t.Helper()

	var methods []string
	var paths []string
	for _, stmt := range statements {
		exprStmt, ok := stmt.(*ast.ExprStmt)
		if !ok {
			continue
		}
		call, ok := exprStmt.X.(*ast.CallExpr)
		if !ok {
			continue
		}
		exprMethods, exprPaths := extractHTTPAssertionConditions(t, call)
		methods = append(methods, exprMethods...)
		paths = append(paths, exprPaths...)
	}
	return methods, paths
}

func extractHTTPAssertionConditions(t *testing.T, call *ast.CallExpr) ([]string, []string) {
	t.Helper()

	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil, nil
	}
	switch selector.Sel.Name {
	case "Equal", "Equalf":
	default:
		return nil, nil
	}
	if len(call.Args) < 3 {
		return nil, nil
	}
	expected := call.Args[1]
	actual := call.Args[2]
	if isHTTPRequestMethodExpr(actual) {
		if method, ok := httpMethodValue(t, expected); ok {
			return []string{method}, nil
		}
	}
	if isHTTPRequestMethodExpr(expected) {
		if method, ok := httpMethodValue(t, actual); ok {
			return []string{method}, nil
		}
	}
	if isHTTPRequestPathExpr(actual) {
		if path, ok := routePathValue(t, expected); ok {
			return nil, []string{path}
		}
	}
	if isHTTPRequestPathExpr(expected) {
		if path, ok := routePathValue(t, actual); ok {
			return nil, []string{path}
		}
	}
	return nil, nil
}

func extractHTTPContractConditions(t *testing.T, expr ast.Expr) ([]string, []string) {
	t.Helper()

	switch node := expr.(type) {
	case *ast.BinaryExpr:
		if node.Op == token.LAND {
			leftMethods, leftPaths := extractHTTPContractConditions(t, node.X)
			rightMethods, rightPaths := extractHTTPContractConditions(t, node.Y)
			return append(leftMethods, rightMethods...), append(leftPaths, rightPaths...)
		}
		if node.Op != token.EQL {
			return nil, nil
		}
		if isHTTPRequestMethodExpr(node.X) {
			if method, ok := httpMethodValue(t, node.Y); ok {
				return []string{method}, nil
			}
		}
		if isHTTPRequestMethodExpr(node.Y) {
			if method, ok := httpMethodValue(t, node.X); ok {
				return []string{method}, nil
			}
		}
		if isHTTPRequestPathExpr(node.X) {
			if path, ok := routePathValue(t, node.Y); ok {
				return nil, []string{path}
			}
		}
		if isHTTPRequestPathExpr(node.Y) {
			if path, ok := routePathValue(t, node.X); ok {
				return nil, []string{path}
			}
		}
	}
	return nil, nil
}

func isHTTPRequestMethodExpr(expr ast.Expr) bool {
	selector, ok := expr.(*ast.SelectorExpr)
	return ok && selector.Sel.Name == "Method"
}

func isHTTPRequestPathExpr(expr ast.Expr) bool {
	pathSelector, ok := expr.(*ast.SelectorExpr)
	if !ok || pathSelector.Sel.Name != "Path" {
		return false
	}
	urlSelector, ok := pathSelector.X.(*ast.SelectorExpr)
	return ok && urlSelector.Sel.Name == "URL"
}

func httpMethodValue(t *testing.T, expr ast.Expr) (string, bool) {
	t.Helper()

	switch value := expr.(type) {
	case *ast.SelectorExpr:
		method, ok := strings.CutPrefix(value.Sel.Name, "Method")
		if !ok || method == "" {
			return "", false
		}
		return strings.ToUpper(method), true
	case *ast.BasicLit:
		if value.Kind != token.STRING {
			return "", false
		}
		method, err := strconv.Unquote(value.Value)
		require.NoError(t, err)
		method = strings.ToUpper(strings.TrimSpace(method))
		return method, method != ""
	default:
		return "", false
	}
}

func routePathValue(t *testing.T, expr ast.Expr) (string, bool) {
	t.Helper()

	path, ok := routePathExpressionValue(t, expr)
	if !ok {
		return "", false
	}
	path = strings.TrimSpace(path)
	return path, strings.HasPrefix(path, "/")
}

func routePathExpressionValue(t *testing.T, expr ast.Expr) (string, bool) {
	t.Helper()

	switch value := expr.(type) {
	case *ast.BasicLit:
		if value.Kind != token.STRING {
			return "", false
		}
		path, err := strconv.Unquote(value.Value)
		require.NoError(t, err)
		return path, true
	case *ast.BinaryExpr:
		if value.Op != token.ADD {
			return "", false
		}
		left, leftOK := routePathExpressionValue(t, value.X)
		right, rightOK := routePathExpressionValue(t, value.Y)
		if !leftOK {
			left = "*"
		}
		if !rightOK {
			right = "*"
		}
		return left + right, true
	default:
		return "*", true
	}
}

func hasHTTPRouteContract(contracts []apiRoute, route apiRoute) bool {
	for _, contract := range contracts {
		if contract.Method == route.Method && routePathPatternMatches(route.Path, contract.Path) {
			return true
		}
	}
	return false
}

func routePathPatternMatches(pattern, actual string) bool {
	patternParts := strings.Split(strings.Trim(pattern, "/"), "/")
	actualParts := strings.Split(strings.Trim(actual, "/"), "/")
	if len(patternParts) == 1 && patternParts[0] == "" {
		patternParts = nil
	}
	if len(actualParts) == 1 && actualParts[0] == "" {
		actualParts = nil
	}

	for i, part := range patternParts {
		if part == "*" {
			return len(actualParts) >= i
		}
		if i >= len(actualParts) {
			return false
		}
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			if actualParts[i] == "" {
				return false
			}
			continue
		}
		if actualParts[i] == "*" {
			continue
		}
		if part != actualParts[i] {
			return false
		}
	}
	return len(patternParts) == len(actualParts)
}

func mustStringArg(t *testing.T, expr ast.Expr) string {
	t.Helper()

	lit, ok := expr.(*ast.BasicLit)
	require.True(t, ok, "expected string literal route path")
	value, err := strconv.Unquote(lit.Value)
	require.NoError(t, err)
	return value
}

func joinRoutePath(prefixes []string, path string) string {
	parts := make([]string, 0, len(prefixes)+1)
	parts = append(parts, prefixes...)
	parts = append(parts, path)

	var joined strings.Builder
	for _, part := range parts {
		clean := strings.Trim(part, "/")
		if clean == "" {
			continue
		}
		joined.WriteString("/")
		joined.WriteString(clean)
	}
	if joined.Len() == 0 {
		return "/"
	}
	return joined.String()
}

func readCLIReference(t *testing.T) string {
	t.Helper()

	payload, err := os.ReadFile(filepath.Join("..", "..", "docs", "CLI.md"))
	require.NoError(t, err)
	return string(payload)
}

func collectKnownCLICommandPaths(t *testing.T) map[string]bool {
	t.Helper()

	commands := map[string]bool{
		"help":                        true,
		"tasks":                       true,
		"matters create-sample":       true, // task routes register outside main.go
		"auth init":                   true,
		"auth logout":                 true,
		"ops backup create":           true,
		"ops backup health":           true,
		"ops backup offsite-sync":     true,
		"ops backup restore-drill":    true,
		"ops backup schedule-systemd": true,
	}
	for _, route := range collectAPIRoutesFromSource(t) {
		command, ok := cliCommandForRoute(route)
		if !ok || command == "" {
			continue
		}
		commands[command] = true
	}
	return commands
}

func collectCLIReferenceExampleCommands(reference string) []string {
	const marker = "go run ./cmd/oa "

	var commands []string
	inEE := false
	for _, line := range strings.Split(reference, "\n") {
		if line == "<!-- Begin EE CLI examples -->" {
			inEE = true
		}
		if line == "<!-- End EE CLI examples -->" {
			inEE = false
		}
		if inEE && !cliFinanceEdition {
			continue
		}
		_, rawCommand, ok := strings.Cut(line, marker)
		if !ok {
			rawCommand, ok = strings.CutPrefix(strings.TrimSpace(line), "oli ")
			if !ok {
				continue
			}
		}
		rawCommand = strings.TrimSpace(rawCommand)
		if rawCommand == "" {
			continue
		}
		commands = append(commands, rawCommand)
	}
	return commands
}

func collectDocumentedCLICommandPaths(t *testing.T, knownCommands map[string]bool, reference string) map[string]bool {
	t.Helper()

	examples := collectCLIReferenceExampleCommands(reference)
	var unknown []string
	documented := make(map[string]bool, len(examples))
	for _, example := range examples {
		command, ok := resolveKnownCLICommandPath(knownCommands, example)
		if !ok {
			unknown = append(unknown, example)
			continue
		}
		documented[command] = true
	}
	sort.Strings(unknown)
	require.Empty(t, unknown, "docs/CLI.md examples with unknown command paths")
	return documented
}

func collectCLIUsageCommandPaths(t *testing.T, knownCommands map[string]bool) map[string]bool {
	t.Helper()

	app, stdout, _ := newTestCLIApp()
	app.printUsage()

	knownList := make([]string, 0, len(knownCommands))
	for command := range knownCommands {
		knownList = append(knownList, command)
	}
	sort.Slice(knownList, func(i, j int) bool {
		if len(knownList[i]) == len(knownList[j]) {
			return knownList[i] < knownList[j]
		}
		return len(knownList[i]) > len(knownList[j])
	})

	usageCommands := map[string]bool{}
	var unknown []string
	inCommands := false
	for _, line := range strings.Split(stdout.String(), "\n") {
		switch line {
		case "Commands:":
			inCommands = true
			continue
		case "":
			inCommands = false
		}
		if !inCommands || !strings.HasPrefix(line, "  ") {
			continue
		}
		raw := strings.TrimSpace(line)
		command, ok := matchKnownCLIUsageCommand(raw, knownList)
		if !ok {
			unknown = append(unknown, raw)
			continue
		}
		usageCommands[command] = true
	}

	sort.Strings(unknown)
	require.Empty(t, unknown, "oa help entries that do not match known CLI commands")
	return usageCommands
}

func matchKnownCLIUsageCommand(line string, knownCommands []string) (string, bool) {
	for _, command := range knownCommands {
		if line == command {
			return command, true
		}
		if strings.HasPrefix(line, command) {
			remainder := strings.TrimPrefix(line, command)
			if len(remainder) > 0 && (remainder[0] == ' ' || remainder[0] == '\t') {
				return command, true
			}
		}
	}
	return "", false
}

func resolveKnownCLICommandPath(knownCommands map[string]bool, rawCommand string) (string, bool) {
	tokens := strings.Fields(rawCommand)
	cleanTokens := make([]string, 0, len(tokens))
	for _, token := range tokens {
		token = strings.TrimRight(token, `\`)
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		cleanTokens = append(cleanTokens, token)
	}

	for length := len(cleanTokens); length > 0; length-- {
		candidate := strings.Join(cleanTokens[:length], " ")
		if knownCommands[candidate] {
			return candidate, true
		}
	}
	return "", false
}

var financeCLICommands = map[apiRoute]string{
	{"GET", "/ledger-checks"}:                             "ledger check",
	{"POST", "/ledger/backfill"}:                          "ledger backfill",
	{"POST", "/bank-accounts/{accountID}/import"}:         "banking transactions import",
	{"POST", "/assets/import"}:                            "assets import",
	{"POST", "/expenses/import"}:                          "expenses import",
	{"POST", "/recurring-invoices/import"}:                "recurring-invoices import",
	{"GET", "/tax-codes"}:                                 "taxcodes list",
	{"GET", "/tax-codes/defaults"}:                        "taxcodes defaults",
	{"POST", "/tax-codes"}:                                "taxcodes create",
	{"PUT", "/tax-codes/{taxCodeID}"}:                     "taxcodes update",
	{"PUT", "/accounts/{accountID}/tax-code"}:             "taxcodes set-account-default",
	{"PUT", "/contacts/{contactID}/tax-code"}:             "taxcodes set-contact-default",
	{"GET", "/tax/hst/workpapers"}:                        "hst list",
	{"POST", "/tax/hst/workpapers"}:                       "hst prepare",
	{"GET", "/tax/hst/workpapers/{workpaperID}"}:          "hst get",
	{"GET", "/tax/hst/workpapers/{workpaperID}/export"}:   "hst get",
	{"POST", "/tax/hst/workpapers/{workpaperID}/approve"}: "hst approve",
}

func cliCommandForRoute(route apiRoute) (string, bool) {
	switch route {
	case apiRoute{Method: "GET", Path: "/health"}:
		return "health", true
	case apiRoute{Method: "GET", Path: "/swagger/*"}:
		return "", true
	case apiRoute{Method: "GET", Path: "/api/demo/status"}:
		return "demo status", true
	case apiRoute{Method: "POST", Path: "/api/demo/reset"}:
		return "demo reset", true
	}

	apiPath, ok := strings.CutPrefix(route.Path, "/api/v1")
	if !ok {
		return "", false
	}

	if financePath, ok := strings.CutPrefix(apiPath, "/tenants/{tenantID}/modules/finance"); ok {
		command, found := financeCLICommands[apiRoute{Method: route.Method, Path: financePath}]
		return command, found
	}

	switch {
	case strings.HasPrefix(apiPath, "/admin/"):
		return adminCLICommand(route.Method, strings.TrimPrefix(apiPath, "/admin"))
	case strings.HasPrefix(apiPath, "/tenants/{tenantID}/"):
		return tenantCLICommand(route.Method, strings.TrimPrefix(apiPath, "/tenants/{tenantID}"))
	}

	switch apiPath {
	case "/agent-runs/claim", "/agent-work/{taskID}/generate-draft", "/agent-work/{taskID}/drafts":
		return commandForMethod(route.Method, map[string]string{"POST": "agent run"})
	case "/agent-runs/{runID}":
		return commandForMethod(route.Method, map[string]string{"PATCH": "agent run"})
	case "/agent-work/{taskID}":
		return commandForMethod(route.Method, map[string]string{"GET": "agent run"})
	case "/agent-work/{taskID}/documents/{documentID}", "/agent-work/{taskID}/column":
		// Direct run-token operations available to other agent clients.
		return "", true
	case "/auth/register":
		return commandForMethod(route.Method, map[string]string{"POST": "auth register"})
	case "/auth/registration":
		return commandForMethod(route.Method, map[string]string{"GET": "auth registration-status"})
	case "/auth/login":
		return commandForMethod(route.Method, map[string]string{"POST": "auth login"})
	case "/auth/refresh":
		return commandForMethod(route.Method, map[string]string{"POST": "auth refresh"})
	case "/auth/logout":
		return commandForMethod(route.Method, map[string]string{"POST": "auth logout"})
	case "/auth/password":
		return commandForMethod(route.Method, map[string]string{"PUT": "auth change-password"})
	case "/auth/password-reset/request":
		return commandForMethod(route.Method, map[string]string{"POST": "auth request-password-reset"})
	case "/auth/password-reset/confirm":
		return commandForMethod(route.Method, map[string]string{"POST": "auth reset-password"})
	case "/auth/sessions":
		return commandForMethod(route.Method, map[string]string{
			"GET":    "auth sessions",
			"DELETE": "auth revoke-all-sessions",
		})
	case "/auth/sessions/{sessionID}":
		return commandForMethod(route.Method, map[string]string{"DELETE": "auth revoke-session"})
	case "/auth/passkeys/login/begin", "/auth/passkeys/login/finish",
		"/me/passkeys", "/me/passkeys/register/begin", "/me/passkeys/register/finish", "/me/passkeys/{passkeyID}":
		// Passkeys need a browser authenticator (navigator.credentials); they are not a CLI capability.
		return "", true
	case "/auth/security-events":
		return commandForMethod(route.Method, map[string]string{"GET": "auth security-events"})
	case "/invitations/{token}":
		return commandForMethod(route.Method, map[string]string{"GET": "invitations get"})
	case "/invitations/accept":
		return commandForMethod(route.Method, map[string]string{"POST": "invitations accept"})
	case "/me":
		return commandForMethod(route.Method, map[string]string{"GET": "auth status", "PUT": "auth update-profile"})
	case "/me/tenants":
		return commandForMethod(route.Method, map[string]string{"GET": "auth tenants"})
	case "/tenants":
		return commandForMethod(route.Method, map[string]string{"POST": "tenant create"})
	case "/tenants/{tenantID}":
		return commandForMethod(route.Method, map[string]string{
			"GET": "tenant get",
			"PUT": "tenant update",
		})
	default:
		return "", false
	}
}

func adminCLICommand(method, path string) (string, bool) {
	switch path {
	case "/backup-status":
		return commandForMethod(method, map[string]string{"GET": "admin backup status"})
	case "/plugin-registries":
		return commandForMethod(method, map[string]string{
			"GET":  "admin registries list",
			"POST": "admin registries create",
		})
	case "/plugin-registries/{id}":
		return commandForMethod(method, map[string]string{"DELETE": "admin registries delete"})
	case "/plugin-registries/{id}/sync":
		return commandForMethod(method, map[string]string{"POST": "admin registries sync"})
	case "/plugins":
		return commandForMethod(method, map[string]string{"GET": "admin plugins list"})
	case "/plugins/search":
		return commandForMethod(method, map[string]string{"GET": "admin plugins search"})
	case "/plugins/permissions":
		return commandForMethod(method, map[string]string{"GET": "admin plugins permissions"})
	case "/plugins/install":
		return commandForMethod(method, map[string]string{"POST": "admin plugins install"})
	case "/plugins/{id}":
		return commandForMethod(method, map[string]string{
			"GET":    "admin plugins get",
			"DELETE": "admin plugins uninstall",
		})
	case "/plugins/{id}/enable":
		return commandForMethod(method, map[string]string{"POST": "admin plugins enable"})
	case "/plugins/{id}/disable":
		return commandForMethod(method, map[string]string{"POST": "admin plugins disable"})
	case "/plugins/{id}/runtime":
		return commandForMethod(method, map[string]string{"GET": "admin plugins runtime status"})
	case "/plugins/{id}/runtime/restart":
		return commandForMethod(method, map[string]string{"POST": "admin plugins runtime restart"})
	default:
		return "", false
	}
}

func tenantCLICommand(method, path string) (string, bool) {
	switch path {
	case "/ai/chat":
		// AI chat is an interactive frontend capability, not a CLI command.
		return "", true
	case "/modules/assistant/unlock/start", "/modules/assistant/unlock/confirm":
		// Email unlock is an interactive, owner-only browser flow, not a CLI command.
		return "", true
	case "/modules/{moduleID}/activate":
		// Code activation refuses API tokens: it is an interactive, owner-only browser flow, not a CLI command.
		return "", true
	case "/complete-onboarding":
		return commandForMethod(method, map[string]string{"POST": "tenant complete-onboarding"})
	case "/audit-events":
		return commandForMethod(method, map[string]string{"GET": "tenant audit-events"})
	case "/webhooks/events":
		return commandForMethod(method, map[string]string{"GET": "webhooks events"})
	case "/webhooks":
		return commandForMethod(method, map[string]string{
			"GET":  "webhooks list",
			"POST": "webhooks create",
		})
	case "/webhooks/{webhookID}":
		return commandForMethod(method, map[string]string{
			"GET":    "webhooks get",
			"PUT":    "webhooks update",
			"DELETE": "webhooks delete",
		})
	case "/webhooks/{webhookID}/deliveries":
		return commandForMethod(method, map[string]string{"GET": "webhooks deliveries"})
	case "/webhooks/{webhookID}/test":
		return commandForMethod(method, map[string]string{"POST": "webhooks test"})
	case "/expenses":
		return commandForMethod(method, map[string]string{
			"GET":  "expenses list",
			"POST": "expenses create",
		})
	case "/expenses/import":
		return commandForMethod(method, map[string]string{"POST": "expenses import"})
	case "/expenses/{expenseID}":
		return commandForMethod(method, map[string]string{"GET": "expenses get"})
	case "/expenses/{expenseID}/submit":
		return commandForMethod(method, map[string]string{"POST": "expenses submit"})
	case "/expenses/{expenseID}/approve":
		return commandForMethod(method, map[string]string{"POST": "expenses approve"})
	case "/expenses/{expenseID}/reject":
		return commandForMethod(method, map[string]string{"POST": "expenses reject"})
	case "/expenses/{expenseID}/post":
		return commandForMethod(method, map[string]string{"POST": "expenses post"})
	case "/period-close-events":
		return commandForMethod(method, map[string]string{"GET": "close events"})
	case "/period-close":
		return commandForMethod(method, map[string]string{"POST": "close period"})
	case "/period-reopen":
		return commandForMethod(method, map[string]string{"POST": "close reopen"})
	case "/year-end-close-status":
		return commandForMethod(method, map[string]string{"GET": "close year-end-status"})
	case "/year-end-close-pack":
		return commandForMethod(method, map[string]string{"GET": "close year-end-pack"})
	case "/year-end-close-audit-evidence":
		return commandForMethod(method, map[string]string{"GET": "close year-end-audit"})
	case "/year-end-close-audit-archive":
		return commandForMethod(method, map[string]string{"GET": "close year-end-archive"})
	case "/year-end-carry-forward":
		return commandForMethod(method, map[string]string{"POST": "close carry-forward"})
	case "/year-end-carry-forward/reverse":
		return commandForMethod(method, map[string]string{"POST": "close reverse-carry-forward"})
	case "/documents":
		return commandForMethod(method, map[string]string{
			"GET":  "documents list",
			"POST": "documents upload",
		})
	case "/documents/review-summary":
		return commandForMethod(method, map[string]string{"POST": "documents review-summary"})
	case "/documents/review-queue":
		return commandForMethod(method, map[string]string{"GET": "documents review-queue"})
	case "/documents/evidence-policy":
		return commandForMethod(method, map[string]string{"POST": "documents evidence-policy"})
	case "/documents/retention":
		return commandForMethod(method, map[string]string{"GET": "documents retention"})
	case "/documents/purge":
		return commandForMethod(method, map[string]string{"POST": "documents purge"})
	case "/documents/{documentID}/download":
		return commandForMethod(method, map[string]string{"GET": "documents download"})
	case "/documents/{documentID}/retention":
		return commandForMethod(method, map[string]string{"PATCH": "documents retention-set"})
	case "/documents/{documentID}/lifecycle":
		return commandForMethod(method, map[string]string{"PATCH": "documents lifecycle-set"})
	case "/documents/{documentID}/legal-hold":
		return commandForMethod(method, map[string]string{"PATCH": "documents legal-hold-set"})
	case "/documents/{documentID}/review":
		return commandForMethod(method, map[string]string{"POST": "documents review"})
	case "/documents/{documentID}/mark-reviewed":
		return commandForMethod(method, map[string]string{"POST": "documents mark-reviewed"})
	case "/documents/{documentID}":
		return commandForMethod(method, map[string]string{"DELETE": "documents delete"})
	case "/api-tokens":
		return commandForMethod(method, map[string]string{
			"GET":  "tokens list",
			"POST": "tokens create",
		})
	case "/api-tokens/{tokenID}":
		return commandForMethod(method, map[string]string{"DELETE": "tokens revoke"})
	case "/migration/provider-presets":
		return commandForMethod(method, map[string]string{"GET": "migration presets"})
	case "/migration/validate":
		return commandForMethod(method, map[string]string{"POST": "migration validate"})
	case "/migration/execution-plan":
		return commandForMethod(method, map[string]string{"POST": "migration plan"})
	case "/migration/execute":
		return commandForMethod(method, map[string]string{"POST": "migration execute"})
	case "/migration/execution-runs":
		return commandForMethod(method, map[string]string{"GET": "migration runs list"})
	case "/migration/execution-runs/{runID}":
		return commandForMethod(method, map[string]string{"GET": "migration runs get"})
	case "/migration/execution-runs/{runID}/events":
		return commandForMethod(method, map[string]string{"GET": "migration runs watch"})
	case "/files":
		return commandForMethod(method, map[string]string{"GET": "files list", "POST": "files upload"})
	case "/files/{fileID}/download":
		return commandForMethod(method, map[string]string{"GET": "files download"})
	case "/files/{fileID}/shares/{scope}/{scopeID}":
		return commandForMethod(method, map[string]string{"DELETE": "files unshare"})
	case "/files/{fileID}/shares":
		return commandForMethod(method, map[string]string{"POST": "files share"})
	case "/contacts":
		return commandForMethod(method, map[string]string{
			"GET":  "contacts list",
			"POST": "contacts create",
		})
	case "/contacts/{contactID}/matters":
		return commandForMethod(method, map[string]string{"GET": "matters list", "POST": "matters create"})
	case "/credentials", "/credentials/{provider}", "/credentials/{provider}/acknowledgement", "/credentials/{provider}/test",
		"/credentials/openrouter/connect/start", "/credentials/openrouter/connect/complete",
		"/agent-models", "/agent-models/{agentID}":
		// Provider secrets, data-sharing consent and agent model assignment require an interactive admin session.
		return "", true
	case "/agent-members":
		return commandForMethod(method, map[string]string{"GET": "agent list", "POST": "agent create"})
	case "/agent-members/{agentID}":
		return commandForMethod(method, map[string]string{"PATCH": "agent rename", "DELETE": "agent revoke"})
	case "/agent-members/{agentID}/runner-credentials":
		return commandForMethod(method, map[string]string{"GET": "agent credentials", "POST": "agent issue-credential"})
	case "/agent-members/{agentID}/runner-credentials/{credentialID}":
		return commandForMethod(method, map[string]string{"DELETE": "agent revoke-credential"})
	case "/agent-members/{agentID}/runs":
		return commandForMethod(method, map[string]string{"GET": "agent runs"})
	case "/agent-members/pause":
		return commandForMethod(method, map[string]string{"PUT": "agent pause"})
	case "/starter-templates":
		return commandForMethod(method, map[string]string{"GET": "tasks starters"})
	case "/starter-templates/{key}/install":
		return commandForMethod(method, map[string]string{"POST": "tasks install-starter"})
	case "/tasks/{taskID}/drafts":
		return commandForMethod(method, map[string]string{"POST": "tasks submit-draft"})
	case "/tasks/{taskID}/review":
		return commandForMethod(method, map[string]string{"GET": "tasks review", "POST": "tasks decide"})
	case "/matters":
		return commandForMethod(method, map[string]string{"GET": "matters workspace"})
	case "/sample-matter":
		return commandForMethod(method, map[string]string{"POST": "matters create-sample"})
	case "/matters/{matterID}/metadata":
		return commandForMethod(method, map[string]string{"PUT": "matters set-metadata"})
	case "/matters/{matterID}/access":
		return commandForMethod(method, map[string]string{"GET": "matters access", "PUT": "matters set-access"})
	case "/matters/{matterID}":
		return commandForMethod(method, map[string]string{"GET": "matters get"})
	case "/search":
		return commandForMethod(method, map[string]string{"GET": "search"})
	case "/contacts/import":
		return commandForMethod(method, map[string]string{"POST": "contacts import"})
	case "/contacts/{contactID}":
		return commandForMethod(method, map[string]string{
			"GET":    "contacts get",
			"PUT":    "contacts update",
			"DELETE": "contacts delete",
		})
	case "/settings/smtp":
		return commandForMethod(method, map[string]string{
			"GET": "email smtp get",
			"PUT": "email smtp update",
		})
	case "/settings/smtp/test":
		return commandForMethod(method, map[string]string{"POST": "email smtp test"})
	case "/email-log":
		return commandForMethod(method, map[string]string{"GET": "email log"})
	case "/employees":
		return commandForMethod(method, map[string]string{
			"GET":  "employees list",
			"POST": "employees create",
		})
	case "/employees/import":
		return commandForMethod(method, map[string]string{"POST": "employees import"})
	case "/employees/{employeeID}":
		return commandForMethod(method, map[string]string{
			"GET": "employees get",
			"PUT": "employees update",
		})
	case "/employees/{employeeID}/salary":
		return commandForMethod(method, map[string]string{"POST": "employees set-salary"})
	case "/employees/{employeeID}/salary-components":
		return commandForMethod(method, map[string]string{
			"GET":  "employees salary-components",
			"POST": "employees add-salary-component",
		})
	case "/payroll-runs":
		return commandForMethod(method, map[string]string{
			"GET":  "payroll runs list",
			"POST": "payroll runs create",
		})
	case "/payroll-runs/import-history":
		return commandForMethod(method, map[string]string{"POST": "payroll import-history"})
	case "/payroll-runs/{runID}":
		return commandForMethod(method, map[string]string{"GET": "payroll runs get"})
	case "/payroll-runs/{runID}/payment-date":
		return commandForMethod(method, map[string]string{"PATCH": "payroll runs set-payment-date"})
	case "/payroll-runs/{runID}/calculate":
		return commandForMethod(method, map[string]string{"POST": "payroll runs calculate"})
	case "/payroll-runs/{runID}/process":
		return commandForMethod(method, map[string]string{"POST": "payroll runs process"})
	case "/payroll-runs/{runID}/approve":
		return commandForMethod(method, map[string]string{"POST": "payroll runs approve"})
	case "/payroll-runs/{runID}/payslips":
		return commandForMethod(method, map[string]string{"GET": "payroll runs payslips"})
	case "/payroll-runs/{runID}/payslips/{payslipID}/pdf":
		return commandForMethod(method, map[string]string{"GET": "payroll runs payslip-pdf"})
	case "/payroll-runs/{runID}/tsd":
		return commandForMethod(method, map[string]string{"POST": "tsd generate"})
	case "/payroll/tax-preview":
		return commandForMethod(method, map[string]string{"POST": "payroll tax-preview"})
	case "/absence-types":
		return commandForMethod(method, map[string]string{"GET": "leave absence-types list"})
	case "/absence-types/{typeID}":
		return commandForMethod(method, map[string]string{"GET": "leave absence-types get"})
	case "/employees/{employeeID}/leave-balances":
		return commandForMethod(method, map[string]string{"GET": "leave balances list"})
	case "/employees/{employeeID}/leave-balances/{year}":
		return commandForMethod(method, map[string]string{"GET": "leave balances by-year"})
	case "/employees/{employeeID}/leave-balances/{year}/{typeID}":
		return commandForMethod(method, map[string]string{"PUT": "leave balances update"})
	case "/employees/{employeeID}/leave-balances/{year}/initialize":
		return commandForMethod(method, map[string]string{"POST": "leave balances initialize"})
	case "/leave-balances/import":
		return commandForMethod(method, map[string]string{"POST": "leave balances import"})
	case "/leave-records":
		return commandForMethod(method, map[string]string{
			"GET":  "leave records list",
			"POST": "leave records create",
		})
	case "/leave-records/{recordID}":
		return commandForMethod(method, map[string]string{"GET": "leave records get"})
	case "/leave-records/{recordID}/approve":
		return commandForMethod(method, map[string]string{"POST": "leave records approve"})
	case "/leave-records/{recordID}/reject":
		return commandForMethod(method, map[string]string{"POST": "leave records reject"})
	case "/leave-records/{recordID}/cancel":
		return commandForMethod(method, map[string]string{"POST": "leave records cancel"})
	case "/tsd":
		return commandForMethod(method, map[string]string{"GET": "tsd list"})
	case "/tsd/{year}/{month}":
		return commandForMethod(method, map[string]string{"GET": "tsd get"})
	case "/tsd/{year}/{month}/xml":
		return commandForMethod(method, map[string]string{"GET": "tsd export-xml"})
	case "/tsd/{year}/{month}/csv":
		return commandForMethod(method, map[string]string{"GET": "tsd export-csv"})
	case "/tsd/import-history":
		return commandForMethod(method, map[string]string{"POST": "tsd import-history"})
	case "/tsd/{year}/{month}/submit":
		return commandForMethod(method, map[string]string{"POST": "tsd mark-submitted"})
	case "/tsd/{year}/{month}/accept":
		return commandForMethod(method, map[string]string{"POST": "tsd mark-accepted"})
	case "/tsd/{year}/{month}/reject":
		return commandForMethod(method, map[string]string{"POST": "tsd mark-rejected"})
	case "/users":
		return commandForMethod(method, map[string]string{"GET": "users list"})
	case "/users/{userID}":
		return commandForMethod(method, map[string]string{"DELETE": "users remove"})
	case "/users/{userID}/role":
		return commandForMethod(method, map[string]string{"PUT": "users update-role"})
	case "/users/{userID}/status":
		return commandForMethod(method, map[string]string{"PUT": "users set-status"})
	case "/users/{userID}/sessions":
		return commandForMethod(method, map[string]string{
			"GET":    "users sessions",
			"DELETE": "users revoke-all-sessions",
		})
	case "/users/{userID}/sessions/{sessionID}":
		return commandForMethod(method, map[string]string{"DELETE": "users revoke-session"})
	case "/users/{userID}/api-tokens":
		return commandForMethod(method, map[string]string{"GET": "users api-tokens"})
	case "/users/{userID}/api-tokens/{tokenID}":
		return commandForMethod(method, map[string]string{"DELETE": "users revoke-api-token"})
	case "/users/{userID}/security-events":
		return commandForMethod(method, map[string]string{"GET": "users security-events"})
	case "/invitations":
		return commandForMethod(method, map[string]string{
			"GET":  "invitations list",
			"POST": "invitations create",
		})
	case "/invitations/{invitationID}":
		return commandForMethod(method, map[string]string{"DELETE": "invitations revoke"})
	case "/plugins":
		return commandForMethod(method, map[string]string{"GET": "plugins list"})
	case "/plugins/{pluginID}/enable":
		return commandForMethod(method, map[string]string{"POST": "plugins enable"})
	case "/plugins/{pluginID}/disable":
		return commandForMethod(method, map[string]string{"POST": "plugins disable"})
	case "/plugins/{pluginID}/settings":
		return commandForMethod(method, map[string]string{
			"GET": "plugins settings get",
			"PUT": "plugins settings update",
		})
	case "/plugins/{pluginID}/runtime/*":
		return commandForMethod(method, map[string]string{
			"GET":    "plugins runtime invoke",
			"POST":   "plugins runtime invoke",
			"PUT":    "plugins runtime invoke",
			"PATCH":  "plugins runtime invoke",
			"DELETE": "plugins runtime invoke",
		})
	default:
		return "", false
	}
}

func commandForMethod(method string, commands map[string]string) (string, bool) {
	command, ok := commands[method]
	return command, ok
}
