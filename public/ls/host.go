package ls

import (
	"github.com/Forge-AI/sand-typescript-go/public/ls/autoimport"
	"github.com/Forge-AI/sand-typescript-go/public/ls/lsconv"
	"github.com/Forge-AI/sand-typescript-go/public/ls/lsutil"
	"github.com/Forge-AI/sand-typescript-go/public/sourcemap"
	"github.com/Forge-AI/sand-typescript-go/public/tspath"
)

type WorkspaceFolder struct {
	Path tspath.RootedDirectoryPath
	Name string
}

type Host interface {
	CaseSensitivity() tspath.CaseSensitivity
	ReadFile(path tspath.RootedFilePath) (contents string, ok bool)
	Converters() *lsconv.Converters
	GetPreferences(activeFile string) lsutil.UserPreferences
	GetWorkspaceFolders() []WorkspaceFolder
	GetECMALineInfo(fileName tspath.RootedFilePath) *sourcemap.ECMALineInfo
	AutoImportRegistry() *autoimport.Registry

	// Used for module specifier completions.
	// ! Do not use for anything else, as this violates the principle that
	// the host is a snapshot-in-time.
	ReadDirectory(path tspath.RootedDirectoryPath, extensions []string, excludes []string, includes []string, depth int) []tspath.RootedFilePath
	GetDirectories(path tspath.RootedDirectoryPath) []string
	DirectoryExists(path tspath.RootedDirectoryPath) bool
	FileExists(path tspath.RootedFilePath) bool
}
