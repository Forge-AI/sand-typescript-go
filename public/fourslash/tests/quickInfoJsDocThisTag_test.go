package fourslash_test

import (
	"testing"

	"github.com/Forge-AI/sand-typescript-go/public/fourslash"
	"github.com/Forge-AI/sand-typescript-go/public/testutil"
)

func TestQuickInfoJsDocThisTag(t *testing.T) {
	t.Parallel()
	defer testutil.RecoverAndFail(t, "Panic on fourslash test")
	const content = `// @strict: true
// @filename: /a.ts
/** @this {number} */
function f/**/() {
    this
}`
	f, done := fourslash.NewFourslash(t, nil /*capabilities*/, content)
	defer done()
	f.VerifyBaselineHover(t)
}
