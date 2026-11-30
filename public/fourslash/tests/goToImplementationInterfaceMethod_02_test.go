package fourslash_test

import (
	"testing"

	"github.com/Forge-AI/sand-typescript-go/public/fourslash"
	"github.com/Forge-AI/sand-typescript-go/public/testutil"
)

func TestGoToImplementationInterfaceMethod_02(t *testing.T) {
	t.Parallel()
	defer testutil.RecoverAndFail(t, "Panic on fourslash test")
	const content = `interface Foo {
    he/*declaration*/llo(): void
}

abstract class AbstractBar implements Foo {
    abstract hello(): void;
}

class Bar extends AbstractBar {
    [|hello|]() {}
}

function whatever(a: AbstractBar) {
    a.he/*function_call*/llo();
}`
	f, done := fourslash.NewFourslash(t, nil /*capabilities*/, content)
	defer done()
	f.VerifyBaselineGoToImplementation(t, "function_call", "declaration")
}
