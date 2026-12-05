package fourslash_test

import (
	"testing"

	"github.com/Forge-AI/sand-typescript-go/public/fourslash"
	"github.com/Forge-AI/sand-typescript-go/public/testutil"
)

func TestFormattingOnSemiColon(t *testing.T) {
	t.Parallel()
	defer testutil.RecoverAndFail(t, "Panic on fourslash test")
	const content = `var  a=b+c^d-e*++f`
	f, done := fourslash.NewFourslash(t, nil /*capabilities*/, content)
	defer done()
	f.GoToEOF(t)
	f.Insert(t, ";")
	f.VerifyCurrentFileContent(t, `var a = b + c ^ d - e * ++f;`)
}
