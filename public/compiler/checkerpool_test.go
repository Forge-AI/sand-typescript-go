package compiler

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/Forge-AI/sand-typescript-go/public/ast"
	"github.com/Forge-AI/sand-typescript-go/public/checker"
	"github.com/Forge-AI/sand-typescript-go/public/core"
	"github.com/Forge-AI/sand-typescript-go/public/diagnostics"
	"github.com/Forge-AI/sand-typescript-go/public/module"
	"github.com/Forge-AI/sand-typescript-go/public/tsoptions"
	"github.com/Forge-AI/sand-typescript-go/public/tspath"
	"github.com/Forge-AI/sand-typescript-go/public/vfs/vfstest"
	"gotest.tools/v3/assert"
)

func TestCheckerGroupStopsOnCancellation(t *testing.T) {
	t.Parallel()
	fs := vfstest.FromMap(map[string]any{
		"/src/a.ts": "export const a = 1;",
		"/src/b.ts": "export const b = 2;",
	}, tspath.CaseSensitive)
	config := tsoptions.NewParsedCommandLine(&core.CompilerOptions{NoLib: core.TSTrue}, []tspath.RootedFilePath{"/src/a.ts", "/src/b.ts"}, nil, "/src", tspath.CaseSensitive)
	program, err := NewProgram(t.Context(), ProgramOptions{
		Config:         config,
		SingleThreaded: core.TSTrue,
		Host:           NewCompilerHost(fs, "/", nil, nil, nil),
	})
	assert.NilError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	visited := 0
	program.compilerCheckerPool.forEachCheckerGroupDo(ctx, program.files, true, func(c *checker.Checker, _ int, file *ast.SourceFile) {
		visited++
		cancel()
		c.GetDiagnostics(ctx, file)
	})
	assert.Equal(t, visited, 1)
}

func TestSemanticDiagnosticsWithCancelledContext(t *testing.T) {
	t.Parallel()
	for _, singleThreaded := range []core.Tristate{core.TSTrue, core.TSFalse} {
		t.Run(singleThreaded.String(), func(t *testing.T) {
			t.Parallel()
			fs := vfstest.FromMap(map[string]any{
				"/src/a.ts": "export const a: string = 1;",
				"/src/b.ts": "export const b: string = 2;",
			}, tspath.CaseSensitive)
			config := tsoptions.NewParsedCommandLine(&core.CompilerOptions{NoLib: core.TSTrue}, []tspath.RootedFilePath{"/src/a.ts", "/src/b.ts"}, nil, "/src", tspath.CaseSensitive)
			program, err := NewProgram(t.Context(), ProgramOptions{
				Config:         config,
				SingleThreaded: singleThreaded,
				Host:           NewCompilerHost(fs, "/", nil, nil, nil),
			})
			assert.NilError(t, err)
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			assert.Equal(t, len(program.GetSemanticDiagnostics(ctx, nil)), 0)
			assert.Equal(t, len(program.GetSemanticDiagnostics(t.Context(), nil)), 2)
		})
	}
}

func newCheckerPoolResetTestProgram(t *testing.T, singleThreaded core.Tristate, factories ProgramFactories) *Program {
	t.Helper()
	fs := vfstest.FromMap(map[string]any{
		"/src/a.ts": `import { b } from "./b"; export const a: number = b;`,
		"/src/b.ts": `export const b: string = "b"; export function f(x: number) { return x; }`,
		"/src/c.ts": `import { f } from "./b"; import { a } from "./a"; f("c"); f(a);`,
		"/src/d.ts": `export interface I { x: number } export const d: I = { x: "d" };`,
		"/src/e.ts": `import { d } from "./d"; import { b } from "./b"; const e: string = d.x + b.length;`,
		"/src/f.ts": "// @ts-expect-error\nexport const f = 1;",
	}, tspath.CaseSensitive)
	files := []tspath.RootedFilePath{"/src/a.ts", "/src/b.ts", "/src/c.ts", "/src/d.ts", "/src/e.ts", "/src/f.ts"}
	config := tsoptions.NewParsedCommandLine(&core.CompilerOptions{NoLib: core.TSTrue, Checkers: new(3)}, files, nil, "/src", tspath.CaseSensitive)
	program, err := NewProgram(t.Context(), ProgramOptions{
		Config:            config,
		SingleThreaded:    singleThreaded,
		Host:              NewCompilerHost(fs, "/", nil, nil, nil),
		CreateCheckerPool: factories.CreateCheckerPool,
		AssignCheckers:    factories.AssignCheckers,
	})
	assert.NilError(t, err)
	return program
}

func getCheckerPoolResetTestDiagnostics(ctx context.Context, program *Program) []*ast.Diagnostic {
	return slices.Concat(program.GetSemanticDiagnostics(ctx, nil), program.GetGlobalDiagnostics(ctx))
}

func assertSameDiagnostics(t *testing.T, got []*ast.Diagnostic, want []*ast.Diagnostic) {
	t.Helper()
	assert.Equal(t, len(got), len(want))
	for i := range want {
		assert.Equal(t, ast.CompareDiagnostics(got[i], want[i]), 0, "diagnostic %d: got %q, want %q", i, got[i].String(), want[i].String())
	}
}

func getCheckerIndexOfFiles(pool *checkerPool) []int {
	indices := make([]int, len(pool.program.files))
	for i, file := range pool.program.files {
		indices[i] = slices.Index(pool.checkers, pool.fileAssociations[file])
	}
	return indices
}

type cancelAfterContext struct {
	context.Context
	remaining atomic.Int64
}

func newCancelAfterContext(parent context.Context, checks int64) *cancelAfterContext {
	ctx := &cancelAfterContext{Context: parent}
	ctx.remaining.Store(checks)
	return ctx
}

func (c *cancelAfterContext) Err() error {
	if c.remaining.Add(-1) < 0 {
		return context.Canceled
	}
	return c.Context.Err()
}

func TestResetCheckerPool(t *testing.T) {
	t.Parallel()
	for _, singleThreaded := range []core.Tristate{core.TSTrue, core.TSFalse} {
		t.Run(singleThreaded.String(), func(t *testing.T) {
			t.Parallel()
			program := newCheckerPoolResetTestProgram(t, singleThreaded, ProgramFactories{})
			pool := program.compilerCheckerPool
			assert.Assert(t, pool != nil)
			want := getCheckerPoolResetTestDiagnostics(t.Context(), program)
			assert.Assert(t, len(want) > 0)
			for _, d := range want {
				assert.Assert(t, d.Code() != diagnostics.Cannot_find_module_0_or_its_corresponding_type_declarations.Code(), d.String())
			}
			oldCheckers := slices.Clone(pool.checkers)
			oldIndices := getCheckerIndexOfFiles(pool)
			if !program.SingleThreaded() {
				assert.Equal(t, len(oldCheckers), 3)
			}

			program.ResetCheckerPool()
			assert.Equal(t, len(pool.checkers), len(oldCheckers))
			for i := range pool.checkers {
				assert.Assert(t, pool.checkers[i] == nil)
				assert.Assert(t, pool.locks[i] == nil)
			}
			assert.Assert(t, pool.fileAssociations == nil)

			assertSameDiagnostics(t, getCheckerPoolResetTestDiagnostics(t.Context(), program), want)
			for i, c := range pool.checkers {
				assert.Assert(t, c != nil)
				assert.Assert(t, !slices.Contains(oldCheckers, c), "checker %d was not recreated", i)
			}
			assert.DeepEqual(t, getCheckerIndexOfFiles(pool), oldIndices)

			// Every accessor sees the recreated checkers.
			program.ResetCheckerPool()
			c, done := program.GetTypeCheckerForFileExclusive(t.Context(), program.files[0])
			assert.Assert(t, c != nil && !slices.Contains(oldCheckers, c))
			done()
			c, _ = program.GetTypeChecker(t.Context())
			assert.Equal(t, c, pool.checkers[0])
			assertSameDiagnostics(t, getCheckerPoolResetTestDiagnostics(t.Context(), program), want)
		})
	}
}

func TestResetCheckerPoolKeepsAssignedCheckers(t *testing.T) {
	t.Parallel()
	var assignment []int
	program := newCheckerPoolResetTestProgram(t, core.TSFalse, ProgramFactories{
		AssignCheckers: func(files []*ast.SourceFile) []int {
			assignment = make([]int, len(files))
			for i := range assignment {
				assignment[i] = (len(files) - 1 - i) % 2
			}
			return assignment
		},
	})
	pool := program.compilerCheckerPool
	want := getCheckerPoolResetTestDiagnostics(t.Context(), program)
	assert.DeepEqual(t, getCheckerIndexOfFiles(pool), assignment)

	program.ResetCheckerPool()
	assertSameDiagnostics(t, getCheckerPoolResetTestDiagnostics(t.Context(), program), want)
	assert.DeepEqual(t, getCheckerIndexOfFiles(pool), assignment)
}

func TestResetCheckerPoolAfterCancellation(t *testing.T) {
	t.Parallel()
	for _, singleThreaded := range []core.Tristate{core.TSTrue, core.TSFalse} {
		t.Run(singleThreaded.String(), func(t *testing.T) {
			t.Parallel()
			want := getCheckerPoolResetTestDiagnostics(t.Context(), newCheckerPoolResetTestProgram(t, singleThreaded, ProgramFactories{}))

			// Cancel after a growing number of context checks until cancellation
			// lands inside a checker, which then refuses to be used again.
			var program *Program
			for checks := int64(0); checks < 10_000 && program == nil; checks++ {
				candidate := newCheckerPoolResetTestProgram(t, singleThreaded, ProgramFactories{})
				candidate.GetSemanticDiagnostics(newCancelAfterContext(t.Context(), checks), nil)
				if slices.ContainsFunc(candidate.compilerCheckerPool.checkers, func(c *checker.Checker) bool {
					return c != nil && c.WasCanceled()
				}) {
					program = candidate
				}
			}
			assert.Assert(t, program != nil, "no context check cancels a checker")

			if program.SingleThreaded() {
				// Without a reset, the canceled checker panics. Panics on worker
				// goroutines would crash the test, so only check this single-threaded.
				func() {
					defer func() {
						assert.Equal(t, recover(), "Checker was previously cancelled")
					}()
					program.GetSemanticDiagnostics(t.Context(), nil)
				}()
			}

			program.ResetCheckerPool()
			assertSameDiagnostics(t, getCheckerPoolResetTestDiagnostics(t.Context(), program), want)
			for _, c := range program.compilerCheckerPool.checkers {
				assert.Assert(t, !c.WasCanceled())
			}
		})
	}
}

func TestResetCheckerPoolWithCustomPool(t *testing.T) {
	t.Parallel()
	var custom *checkerPool
	program := newCheckerPoolResetTestProgram(t, core.TSTrue, ProgramFactories{
		CreateCheckerPool: func(p *Program) CheckerPool {
			custom = newCheckerPool(p)
			return custom
		},
	})
	assert.Assert(t, program.compilerCheckerPool == nil)
	c, done := program.GetTypeChecker(t.Context())
	done()
	program.ResetCheckerPool()
	assert.Equal(t, custom.checkers[0], c)
}

func TestGetSourceFileForResolvedModuleUsesResolvedPath(t *testing.T) {
	t.Parallel()
	path := tspath.PathKey("/resolved.ts")
	file := &ast.SourceFile{}
	program := &Program{
		filesByPath: map[tspath.PathKey]*ast.SourceFile{
			path: file,
		},
	}

	resolved := &module.ResolvedModule{
		ResolvedFileName: tspath.RootedFilePath("/different.ts"),
		ResolvedPath:     path,
	}
	if got := program.GetSourceFileForResolvedModule(resolved); got != file {
		t.Fatalf("GetSourceFileForResolvedModule() = %p, want %p", got, file)
	}
}

func TestGetCheckerAssociationBaseWeight(t *testing.T) {
	t.Parallel()
	if got := getCheckerAssociationBaseWeight(100, 2500); got != 125 {
		t.Fatalf("getCheckerAssociationBaseWeight() = %d, want 125", got)
	}
}

func TestShouldPrioritizeSourceFiles(t *testing.T) {
	t.Parallel()
	if !shouldPrioritizeSourceFiles(1000, 100, 4) {
		t.Fatal("shouldPrioritizeSourceFiles() = false, want true")
	}
	if !shouldPrioritizeSourceFiles(1000, 125, 4) {
		t.Fatal("shouldPrioritizeSourceFiles() = false at boundary, want true")
	}
	if shouldPrioritizeSourceFiles(1000, 126, 4) {
		t.Fatal("shouldPrioritizeSourceFiles() = true, want false")
	}
}

func TestGetCheckerAssociationPolicy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name              string
		totalWeight       int
		declarationWeight int
		checkerCount      int
		want              checkerAssociationPolicy
	}{
		{
			name:              "source dominated at any checker count",
			totalWeight:       1000,
			declarationWeight: 100,
			checkerCount:      2,
			want: checkerAssociationPolicy{
				prioritizeSourceFiles:      true,
				sourceFileWeightMultiplier: 1,
				balancePenaltyMultiplier:   checkerAssociationPrioritizedSourcePenalty,
			},
		},
		{
			name:              "declaration heavy with few checkers",
			totalWeight:       1000,
			declarationWeight: 400,
			checkerCount:      2,
			want: checkerAssociationPolicy{
				sourceFileWeightMultiplier: 1,
				balancePenaltyMultiplier:   1,
			},
		},
		{
			name:              "source dominated with many checkers",
			totalWeight:       1000,
			declarationWeight: 50,
			checkerCount:      8,
			want: checkerAssociationPolicy{
				prioritizeSourceFiles:      true,
				sourceFileWeightMultiplier: 1,
				balancePenaltyMultiplier:   checkerAssociationPrioritizedSourcePenalty,
			},
		},
		{
			name:              "declaration heavy with many checkers",
			totalWeight:       1000,
			declarationWeight: 400,
			checkerCount:      4,
			want: checkerAssociationPolicy{
				sourceFileWeightMultiplier: checkerAssociationSourceFileWeightMultiplier,
				balancePenaltyMultiplier:   checkerAssociationBalancePenaltyMultiplier,
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := getCheckerAssociationPolicy(test.totalWeight, test.declarationWeight, test.checkerCount); got != test.want {
				t.Fatalf("getCheckerAssociationPolicy() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestGetCheckerAssociationOrder(t *testing.T) {
	t.Parallel()
	if got := getCheckerAssociationOrder([]int{5, 10, 7, 2}, []bool{true, false, false, true}, true); !slices.Equal(got, []int{1, 2, 0, 3}) {
		t.Fatalf("getCheckerAssociationOrder() = %v, want [1 2 0 3]", got)
	}
	if got := getCheckerAssociationOrder([]int{5}, []bool{false}, false); got != nil {
		t.Fatalf("getCheckerAssociationOrder() = %v, want nil", got)
	}
}

func TestGetCheckerAssociationWeights(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		baseWeights  []int
		importCounts []int
		want         []int
	}{
		{
			name:         "normalizes import work to syntax work",
			baseWeights:  []int{100, 50, 25},
			importCounts: []int{0, 1, 3},
			want:         []int{100, 93, 154},
		},
		{
			name:         "no imports preserves base weights",
			baseWeights:  []int{100, 50, 25},
			importCounts: []int{0, 0, 0},
			want:         []int{100, 50, 25},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := getCheckerAssociationWeights(test.baseWeights, test.importCounts)
			if !slices.Equal(got, test.want) {
				t.Fatalf("getCheckerAssociationWeights(%v, %v) = %v, want %v", test.baseWeights, test.importCounts, got, test.want)
			}
		})
	}
}

func TestGetCheckerAssociations(t *testing.T) {
	t.Parallel()

	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		if got := getCheckerAssociationsInOrder(nil, nil, nil, 4, checkerAssociationBalancePenaltyMultiplier); got != nil {
			t.Fatalf("getCheckerAssociationsInOrder() = %v, want nil", got)
		}
	})

	t.Run("balances disconnected files", func(t *testing.T) {
		t.Parallel()
		got := getCheckerAssociationsInOrder(
			[]int{1, 1, 1, 1, 1, 1},
			make([][]int, 6),
			nil,
			3,
			1,
		)
		want := []int{0, 1, 2, 0, 1, 2}
		if !slices.Equal(got, want) {
			t.Fatalf("getCheckerAssociationsInOrder() = %v, want %v", got, want)
		}
	})

	t.Run("uses program order", func(t *testing.T) {
		t.Parallel()
		got := getCheckerAssociationsInOrder(
			[]int{1, 3, 2},
			make([][]int, 3),
			nil,
			2,
			1,
		)
		want := []int{0, 1, 0}
		if !slices.Equal(got, want) {
			t.Fatalf("getCheckerAssociationsInOrder() = %v, want %v", got, want)
		}
	})

	t.Run("keeps dense components together", func(t *testing.T) {
		t.Parallel()
		got := getCheckerAssociationsInOrder(
			[]int{1, 1, 1, 1, 1, 1},
			[][]int{
				{1, 2},
				{0, 2},
				{0, 1},
				{4, 5},
				{3, 5},
				{3, 4},
			},
			nil,
			2,
			1,
		)
		want := []int{0, 0, 0, 1, 1, 1}
		if !slices.Equal(got, want) {
			t.Fatalf("getCheckerAssociationsInOrder() = %v, want %v", got, want)
		}
	})

	t.Run("respects weighted balance cap", func(t *testing.T) {
		t.Parallel()
		weights := []int{8, 7, 6, 5, 4, 3, 2, 1}
		got := getCheckerAssociationsInOrder(weights, make([][]int, len(weights)), nil, 3, 1)
		loads := make([]int, 3)
		for i, checkerIndex := range got {
			loads[checkerIndex] += weights[i]
		}
		for checkerIndex, load := range loads {
			if load > 13 {
				t.Fatalf("checker %d load = %d, want at most 13; associations = %v", checkerIndex, load, got)
			}
		}
	})
}
