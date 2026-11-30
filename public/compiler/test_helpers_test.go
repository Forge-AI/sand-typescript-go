package compiler_test

import (
	"github.com/Forge-AI/sand-typescript-go/public/core"
	"github.com/Forge-AI/sand-typescript-go/public/tspath"
)

func testFileNames(fileNames ...string) []tspath.RootedFilePath {
	return core.Map(fileNames, tspath.RootedFilePathFromNormalized)
}
