package fourslash_test

import (
	"testing"

	"github.com/Forge-AI/sand-typescript-go/public/fourslash"
	"github.com/Forge-AI/sand-typescript-go/public/testutil"
)

func TestCodeFixAddMissingFunctionDeclaration19(t *testing.T) {
	t.Parallel()
	defer testutil.RecoverAndFail(t, "Panic on fourslash test")
	const content = `declare function f(x: number): any;
f(foo);`
	f, done := fourslash.NewFourslash(t, nil /*capabilities*/, content)
	defer done()
	f.VerifyCodeFixNotAvailable(t, "fixMissingFunctionDeclaration")
}
