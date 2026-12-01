package incremental

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Forge-AI/sand-typescript-go/public/compiler"
	"github.com/Forge-AI/sand-typescript-go/public/core"
	"github.com/Forge-AI/sand-typescript-go/public/tsoptions"
	"github.com/Forge-AI/sand-typescript-go/public/tspath"
	"github.com/Forge-AI/sand-typescript-go/public/vfs/vfstest"
	"gotest.tools/v3/assert"
)

const noEmitTestLib = deletionTestLib + `interface Window {}
declare var window: Window;
`

func noEmitCheckOptions() *core.CompilerOptions {
	return &core.CompilerOptions{NoEmit: core.TSTrue, Strict: core.TSTrue}
}

func noEmitIncrementalOptions() *core.CompilerOptions {
	return &core.CompilerOptions{NoEmit: core.TSTrue, Strict: core.TSTrue, Incremental: core.TSTrue}
}

type signatureTestBuild struct {
	program *Program
	// dtsEmits counts the declaration emits done to compute signatures.
	dtsEmits atomic.Int32
}

// newSignatureTestBuild creates the incremental program of the files under /project, in the order of
// roots when given, without collecting the affected files yet.
func newSignatureTestBuild(t *testing.T, files map[string]string, roots []string, options *core.CompilerOptions, old *Program) *signatureTestBuild {
	t.Helper()
	files = maps.Clone(files)
	files["/lib/"+tsoptions.GetDefaultLibFileName(options)] = noEmitTestLib
	if roots == nil {
		for name := range files {
			if strings.HasPrefix(name, "/project/") {
				roots = append(roots, name)
			}
		}
		slices.Sort(roots)
	}
	host := compiler.NewCompilerHost(vfstest.FromMap(files, tspath.CaseSensitive), "/lib", nil, nil, nil)
	config := tsoptions.NewParsedCommandLine(options, core.Map(roots, func(name string) tspath.RootedFilePath {
		return tspath.ToRootedFilePath(name, "/project")
	}), nil, "/project", tspath.CaseSensitive)
	program, err := compiler.NewProgram(t.Context(), compiler.ProgramOptions{Config: config, Host: host, SingleThreaded: core.TSTrue})
	assert.NilError(t, err)
	build := &signatureTestBuild{}
	// Single threaded, every signature emit starts and ends a nested emit, reading the clock twice.
	build.program = NewProgram(program, old, CreateHost(host), func() time.Time {
		build.dtsEmits.Add(1)
		return time.Time{}
	}, true)
	return build
}

func (b *signatureTestBuild) emits() int {
	return int(b.dtsEmits.Load()) / 2
}

// collectAffected handles the changed files and returns the project files whose semantic diagnostics are to be recomputed.
func (b *signatureTestBuild) collectAffected(t *testing.T) []string {
	t.Helper()
	collectAllAffectedFiles(t.Context(), b.program)
	var invalidated []string
	for _, file := range b.program.program.GetSourceFiles() {
		if !strings.HasPrefix(string(file.FileName()), "/project/") {
			continue
		}
		if _, ok := b.program.snapshot.semanticDiagnosticsPerFile.Load(file.PathKey()); !ok {
			invalidated = append(invalidated, string(file.FileName()))
		}
	}
	slices.Sort(invalidated)
	return invalidated
}

func (b *signatureTestBuild) diagnostics(t *testing.T) []string {
	t.Helper()
	var result []string
	for _, d := range b.program.GetSemanticDiagnostics(t.Context(), nil) {
		result = append(result, fmt.Sprintf("%s(%d): TS%d: %s", d.File().FileName(), d.Pos(), d.Code(), d.MessageText()))
	}
	return result
}

func (b *signatureTestBuild) hasVersionSignature(t *testing.T, fileName string) bool {
	t.Helper()
	info, ok := b.program.snapshot.fileInfos.Load(tspath.PathKey(fileName))
	assert.Assert(t, ok, fileName)
	return info.signature == info.version
}

// computedSignatures returns the files whose declaration signatures were computed.
func (b *signatureTestBuild) computedSignatures() []string {
	var result []string
	for path, kind := range b.program.testingData.UpdatedSignatureKinds {
		if kind == SignatureUpdateKindComputedDts {
			result = append(result, string(path))
		}
	}
	slices.Sort(result)
	return result
}

type signatureTestEdit struct {
	files []map[string]string
	roots [][]string
}

// run builds every version of the files on top of the previous one, and checks the
// diagnostics of each against a build without old program. It returns the last build
// with its invalidated files.
func (e signatureTestEdit) run(t *testing.T, options *core.CompilerOptions) (*signatureTestBuild, []string) {
	t.Helper()
	var old *Program
	var build *signatureTestBuild
	var invalidated []string
	for i, files := range e.files {
		var roots []string
		if e.roots != nil {
			roots = e.roots[i]
		}
		build = newSignatureTestBuild(t, files, roots, options, old)
		invalidated = build.collectAffected(t)
		warm := build.diagnostics(t)
		cold := newSignatureTestBuild(t, files, roots, options, nil).diagnostics(t)
		assert.DeepEqual(t, warm, cold)
		old = build.program
	}
	return build, invalidated
}

func withFiles(files map[string]string, changes map[string]string) map[string]string {
	result := maps.Clone(files)
	for name, text := range changes {
		if text == "" {
			delete(result, name)
		} else {
			result[name] = text
		}
	}
	return result
}

var sharedEditFiles = map[string]string{
	"/project/types.ts": `export interface Item { id: number }`,
	// Direct importer.
	"/project/direct.ts": `import type { Item } from "./types"; export const direct: Item = { id: 1 };`,
	// Re-exports through barrels, two and three hops away.
	"/project/barrel.ts":     `export * from "./types";`,
	"/project/viaBarrel.ts":  `import type { Item } from "./barrel"; export const viaBarrel: Item = { id: 2 };`,
	"/project/barrel2.ts":    `export * from "./barrel";`,
	"/project/viaBarrel2.ts": `import type { Item } from "./barrel2"; export const viaBarrel2: Item = { id: 3 };`,
	// Inferred return type depending on the shared type.
	"/project/infer.ts": `import type { Item } from "./types"; export function getId(item: Item) { return item.id; }`,
	"/project/user.ts":  `import { getId } from "./infer"; export const n: number = getId({ id: 4 } as never);`,
	// Diamond.
	"/project/left.ts":      `import type { Item } from "./types"; export type Left = Item;`,
	"/project/right.ts":     `import type { Item } from "./types"; export type Right = Item["id"];`,
	"/project/top.ts":       `import type { Left } from "./left"; import type { Right } from "./right"; export const left: Left = { id: 5 }; export const right: Right = 6;`,
	"/project/unrelated.ts": `export const unrelated = 1;`,
}

var sharedEditDependents = []string{
	"/project/barrel.ts",
	"/project/barrel2.ts",
	"/project/direct.ts",
	"/project/infer.ts",
	"/project/left.ts",
	"/project/right.ts",
	"/project/top.ts",
	"/project/user.ts",
	"/project/viaBarrel.ts",
	"/project/viaBarrel2.ts",
}

func TestNoEmitSharedSignatureEditSkipsReferencingFileSignatures(t *testing.T) {
	t.Parallel()
	edit := signatureTestEdit{files: []map[string]string{
		sharedEditFiles,
		withFiles(sharedEditFiles, map[string]string{"/project/types.ts": `export interface Item { id: string }`}),
	}}
	build, invalidated := edit.run(t, noEmitCheckOptions())
	assert.DeepEqual(t, invalidated, slices.Sorted(slices.Values(append([]string{"/project/types.ts"}, sharedEditDependents...))))
	assert.Equal(t, build.emits(), 1)
	assert.DeepEqual(t, build.computedSignatures(), []string{"/project/types.ts"})
	for _, dependent := range sharedEditDependents {
		assert.Assert(t, build.hasVersionSignature(t, dependent), dependent)
	}
	assert.Equal(t, len(build.diagnostics(t)), 6)

	// Signatures of the dependents are computed when tracked for emit, and the same files are invalidated.
	incrementalBuild, incrementalInvalidated := edit.run(t, noEmitIncrementalOptions())
	assert.DeepEqual(t, incrementalInvalidated, invalidated)
	assert.Assert(t, incrementalBuild.emits() > 1)
	assert.Assert(t, !incrementalBuild.hasVersionSignature(t, "/project/direct.ts"))
	assert.DeepEqual(t, incrementalBuild.diagnostics(t), build.diagnostics(t))
}

func TestNoEmitSharedEditThenDependentEdit(t *testing.T) {
	t.Parallel()
	// A dependent whose signature was reset to its version is treated as changed on its next edit.
	changed := withFiles(sharedEditFiles, map[string]string{"/project/types.ts": `export interface Item { id: string }`})
	build, invalidated := signatureTestEdit{files: []map[string]string{
		sharedEditFiles,
		changed,
		withFiles(changed, map[string]string{"/project/infer.ts": `import type { Item } from "./types"; export function getId(item: Item) { return item.id; } // edit`}),
	}}.run(t, noEmitCheckOptions())
	assert.DeepEqual(t, invalidated, []string{"/project/infer.ts", "/project/user.ts"})
	assert.Equal(t, build.emits(), 1)
	assert.Assert(t, !build.hasVersionSignature(t, "/project/infer.ts"))
	assert.Assert(t, build.hasVersionSignature(t, "/project/user.ts"))
}

func TestNoEmitSharedBodyOnlyEditInvalidatesNoReferencingFiles(t *testing.T) {
	t.Parallel()
	files := withFiles(sharedEditFiles, map[string]string{"/project/types.ts": `export interface Item { id: number } export function base(): number { return 1; }`})
	build, invalidated := signatureTestEdit{files: []map[string]string{
		files,
		// The first edit replaces the version signature with the declaration signature.
		withFiles(files, map[string]string{"/project/types.ts": `export interface Item { id: number } export function base(): number { return 2; }`}),
		withFiles(files, map[string]string{"/project/types.ts": `export interface Item { id: number } export function base(): number { return 3; }`}),
	}}.run(t, noEmitCheckOptions())
	assert.DeepEqual(t, invalidated, []string{"/project/types.ts"})
	assert.Equal(t, build.emits(), 1)
	assert.Equal(t, len(build.diagnostics(t)), 0)
}

func TestNoEmitSignatureEditWithBodyOnlyEditOfReferencingFile(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"/project/types.ts": `export interface Item { id: number }`,
		"/project/mid.ts":   `import type { Item } from "./types"; export function check(item: Item): void { void item; }`,
		"/project/leaf.ts":  `import { check } from "./mid"; check({ id: 1 });`,
	}
	for _, options := range []*core.CompilerOptions{noEmitCheckOptions(), noEmitIncrementalOptions()} {
		build, invalidated := signatureTestEdit{files: []map[string]string{
			files,
			// The first edit replaces the version signature of mid.ts with its declaration signature.
			withFiles(files, map[string]string{"/project/mid.ts": files["/project/mid.ts"] + " // edit"}),
			withFiles(files, map[string]string{
				"/project/types.ts": `export interface Item { id: string }`,
				"/project/mid.ts":   files["/project/mid.ts"] + " // edit 2",
			}),
		}}.run(t, options)
		assert.DeepEqual(t, invalidated, []string{"/project/leaf.ts", "/project/mid.ts", "/project/types.ts"})
		assert.Equal(t, build.program.testingData.UpdatedSignatureKinds["/project/mid.ts"], SignatureUpdateKindComputedDts)
		assert.Assert(t, !build.hasVersionSignature(t, "/project/mid.ts"))
		assert.Assert(t, build.hasVersionSignature(t, "/project/leaf.ts"))
		assert.Equal(t, len(build.diagnostics(t)), 1)
	}
}

var globalScopeFiles = map[string]string{
	"/project/globals.d.ts": `declare const API_URL: number;`,
	"/project/script.ts":    `declare const SCRIPT_VALUE: number;`,
	"/project/app.ts":       `export const url: number = API_URL; export const value: number = SCRIPT_VALUE; export const flag: boolean = window.flag;`,
	"/project/a.ts":         `export function a() { return 1; }`,
	"/project/b.ts":         `import { a } from "./a"; export function b() { return a(); }`,
}

func assertNoSignaturesComputed(t *testing.T, build *signatureTestBuild, except ...string) {
	t.Helper()
	assert.DeepEqual(t, build.computedSignatures(), except)
	assert.Equal(t, build.emits(), len(except))
	for name := range build.program.snapshot.fileInfos.Keys() {
		if !strings.HasPrefix(string(name), "/project/") || slices.Contains(except, string(name)) {
			continue
		}
		assert.Assert(t, build.hasVersionSignature(t, string(name)), name)
	}
}

func TestNoEmitGlobalScopeEditsUseVersionSignatures(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		changes  map[string]string
		computed []string
	}{
		{"declaration file edit", map[string]string{"/project/globals.d.ts": `declare const API_URL: string;`}, nil},
		{"global script edit", map[string]string{"/project/script.ts": `declare const SCRIPT_VALUE: string;`}, []string{"/project/script.ts"}},
		{"global declaration added", map[string]string{"/project/env.d.ts": `interface Window { flag: boolean }`}, nil},
		{"global augmentation added", map[string]string{"/project/env.ts": `export {}; declare global { interface Window { flag: boolean } }`}, []string{"/project/env.ts"}},
		{"global file deleted with module", map[string]string{"/project/globals.d.ts": "", "/project/a.ts": "", "/project/b.ts": `export function b() { return 1; }`}, []string{"/project/b.ts"}},
		{"global script converted to module", map[string]string{"/project/script.ts": `export declare const SCRIPT_VALUE: number;`}, []string{"/project/script.ts"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			build, invalidated := signatureTestEdit{files: []map[string]string{
				globalScopeFiles,
				withFiles(globalScopeFiles, test.changes),
			}}.run(t, noEmitCheckOptions())
			assertNoSignaturesComputed(t, build, test.computed...)
			for _, file := range build.program.program.GetSourceFiles() {
				if strings.HasPrefix(string(file.FileName()), "/project/") {
					assert.Assert(t, slices.Contains(invalidated, string(file.FileName())), file.FileName())
				}
			}
		})
	}
}

func TestNoEmitGlobalScopeInvalidationDoesNotKeepStaleSignatures(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"/project/globals.d.ts": `declare const GLOBAL_VALUE: number;`,
		"/project/x.ts":         `export const v = GLOBAL_VALUE;`,
		"/project/y.ts":         `import { v } from "./x"; export const n: string = v;`,
	}
	for _, test := range []struct {
		name    string
		changes map[string]string
	}{
		{"global edited", map[string]string{"/project/globals.d.ts": `declare const GLOBAL_VALUE: string;`}},
		{"global deleted", map[string]string{"/project/globals.d.ts": ""}},
		{"global converted to module", map[string]string{"/project/globals.d.ts": `export declare const GLOBAL_VALUE: number;`}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			// x.ts has the declaration signature of `v: number` when the global change makes `v` a string or any.
			// Editing it back to `v: number` must still recheck y.ts.
			withSignature := withFiles(files, map[string]string{"/project/x.ts": files["/project/x.ts"] + " // edit"})
			globalChanged := withFiles(withSignature, test.changes)
			build, invalidated := signatureTestEdit{files: []map[string]string{
				files,
				withSignature,
				globalChanged,
				withFiles(globalChanged, map[string]string{"/project/x.ts": `export const v: number = 1;`}),
			}}.run(t, noEmitCheckOptions())
			assert.Assert(t, slices.Contains(invalidated, "/project/y.ts"))
			assert.Equal(t, len(build.diagnostics(t)), 1)
		})
	}
}

func TestNoEmitGlobalFileDeletionDoesNotComputeSignatures(t *testing.T) {
	t.Parallel()
	build := newSignatureTestBuild(t, globalScopeFiles, nil, noEmitCheckOptions(), nil)
	build.diagnostics(t)
	deleted := newSignatureTestBuild(t, withFiles(globalScopeFiles, map[string]string{"/project/globals.d.ts": ""}), nil, noEmitCheckOptions(), build.program)
	// Every file is invalidated without becoming a changed file whose signature would be computed.
	assert.Equal(t, deleted.program.snapshot.changedFilesSet.Size(), 0)
	assert.Equal(t, deleted.program.snapshot.semanticDiagnosticsPerFile.Size(), 0)
	assert.Equal(t, len(deleted.diagnostics(t)), 2)
	assert.Equal(t, deleted.emits(), 0)

	incremental := newSignatureTestBuild(t, globalScopeFiles, nil, noEmitIncrementalOptions(), nil)
	incremental.diagnostics(t)
	incrementalDeleted := newSignatureTestBuild(t, withFiles(globalScopeFiles, map[string]string{"/project/globals.d.ts": ""}), nil, noEmitIncrementalOptions(), incremental.program)
	assert.Equal(t, incrementalDeleted.program.snapshot.changedFilesSet.Size(), 4)
	assert.DeepEqual(t, incrementalDeleted.diagnostics(t), deleted.diagnostics(t))
	assert.Assert(t, incrementalDeleted.emits() > 0)
}

func TestNoEmitGlobalScopeFileReferencingChangedFile(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"/project/types.ts":   `export interface Item { id: number }`,
		"/project/globals.ts": `import type { Item } from "./types"; declare global { var current: Item; }`,
		"/project/app.ts":     `export const id: number = current.id;`,
		"/project/other.ts":   `export const other = 1;`,
	}
	build, invalidated := signatureTestEdit{files: []map[string]string{
		files,
		withFiles(files, map[string]string{"/project/types.ts": `export interface Item { id: string }`}),
	}}.run(t, noEmitCheckOptions())
	assert.DeepEqual(t, invalidated, []string{"/project/app.ts", "/project/globals.ts", "/project/other.ts", "/project/types.ts"})
	assertNoSignaturesComputed(t, build, "/project/types.ts")
	assert.Equal(t, len(build.diagnostics(t)), 1)
}

func TestNoEmitGlobalFileOrderChange(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"/project/first.ts":  `var value = 1;`,
		"/project/second.ts": `var value = "";`,
		"/project/app.ts":    `export const app = 1;`,
	}
	build, invalidated := signatureTestEdit{
		files: []map[string]string{files, files},
		roots: [][]string{
			{"/project/first.ts", "/project/second.ts", "/project/app.ts"},
			{"/project/second.ts", "/project/first.ts", "/project/app.ts"},
		},
	}.run(t, noEmitCheckOptions())
	assert.DeepEqual(t, invalidated, []string{"/project/app.ts", "/project/first.ts", "/project/second.ts"})
	assertNoSignaturesComputed(t, build)
	assert.Equal(t, len(build.diagnostics(t)), 1)
}

func TestNoEmitSignatureComputationKeptWhenEmitStateIsTracked(t *testing.T) {
	t.Parallel()
	edit := signatureTestEdit{files: []map[string]string{
		sharedEditFiles,
		withFiles(sharedEditFiles, map[string]string{"/project/types.ts": `export interface Item { id: string }`}),
	}}
	for _, test := range []struct {
		name    string
		options *core.CompilerOptions
	}{
		{"incremental", noEmitIncrementalOptions()},
		{"composite", &core.CompilerOptions{NoEmit: core.TSTrue, Strict: core.TSTrue, Composite: core.TSTrue}},
		{"assumeChangesOnlyAffectDirectDependencies", &core.CompilerOptions{NoEmit: core.TSTrue, Strict: core.TSTrue, AssumeChangesOnlyAffectDirectDependencies: core.TSTrue}},
		{"emit", &core.CompilerOptions{Strict: core.TSTrue}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			build, _ := edit.run(t, test.options)
			// Besides types.ts, the signatures of direct, barrel, infer, left and right are computed.
			assert.Assert(t, build.emits() >= 6, build.emits())
			assert.Equal(t, build.program.testingData.UpdatedSignatureKinds["/project/direct.ts"], SignatureUpdateKindComputedDts)
		})
	}

	build := newSignatureTestBuild(t, globalScopeFiles, nil, noEmitIncrementalOptions(), nil)
	build.diagnostics(t)
	edited := newSignatureTestBuild(t, withFiles(globalScopeFiles, map[string]string{"/project/globals.d.ts": `declare const API_URL: string;`}), nil, noEmitIncrementalOptions(), build.program)
	edited.diagnostics(t)
	assert.Equal(t, edited.program.testingData.UpdatedSignatureKinds["/project/a.ts"], SignatureUpdateKindComputedDts)
}
