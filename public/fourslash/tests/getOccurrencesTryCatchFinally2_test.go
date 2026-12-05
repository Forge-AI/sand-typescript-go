package fourslash_test

import (
	"testing"

	"github.com/Forge-AI/sand-typescript-go/public/fourslash"
	. "github.com/Forge-AI/sand-typescript-go/public/fourslash/tests/util"
	"github.com/Forge-AI/sand-typescript-go/public/testutil"
)

func TestGetOccurrencesTryCatchFinally2(t *testing.T) {
	t.Parallel()
	defer testutil.RecoverAndFail(t, "Panic on fourslash test")
	const content = `try {
    [|t/*1*/r/*2*/y|] {
    }
    [|c/*3*/atch|] (x) {
    }

    try {
    }
    finally {
    }
}
catch (e) {
}
finally {
}`
	f, done := fourslash.NewFourslash(t, nil /*capabilities*/, content)
	defer done()
	f.VerifyBaselineDocumentHighlights(t, nil /*preferences*/, ToAny(f.Markers())...)
}
