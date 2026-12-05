package fourslash_test

import (
	"testing"

	"github.com/Forge-AI/sand-typescript-go/public/fourslash"
	"github.com/Forge-AI/sand-typescript-go/public/testutil"
)

func TestGetOutliningForTupleType(t *testing.T) {
	t.Parallel()
	defer testutil.RecoverAndFail(t, "Panic on fourslash test")
	const content = `type A =[| [
    number,
    number,
    number
]|]

type B =[| [
    [|[
        [|[
            number,
            number,
            number
        ]|]
    ]|]
]|]`
	f, done := fourslash.NewFourslash(t, nil /*capabilities*/, content)
	defer done()
	f.VerifyOutliningSpans(t)
}
