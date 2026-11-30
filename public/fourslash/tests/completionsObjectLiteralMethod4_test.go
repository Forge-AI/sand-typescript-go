package fourslash_test

import (
	"testing"

	"github.com/Forge-AI/sand-typescript-go/public/core"
	"github.com/Forge-AI/sand-typescript-go/public/fourslash"
	. "github.com/Forge-AI/sand-typescript-go/public/fourslash/tests/util"
	"github.com/Forge-AI/sand-typescript-go/public/ls"
	"github.com/Forge-AI/sand-typescript-go/public/ls/lsutil"
	"github.com/Forge-AI/sand-typescript-go/public/lsp/lsproto"
	"github.com/Forge-AI/sand-typescript-go/public/testutil"
)

func TestCompletionsObjectLiteralMethod4(t *testing.T) {
	t.Parallel()
	defer testutil.RecoverAndFail(t, "Panic on fourslash test")
	const content = `// @newline: LF
// @Filename: a.ts
interface IFoo {
    bar(this: IFoo): void;
}
const obj: IFoo = {
    /*1*/
}`
	f, done := fourslash.NewFourslash(t, fourslash.GetDefaultCapabilitiesWithOptions(&fourslash.ClientCapabilitiesOptions{
		CompletionItem: &lsproto.ClientCompletionItemOptions{
			SnippetSupport:      new(true),
			LabelDetailsSupport: new(true),
		},
	}), content)
	defer done()
	f.VerifyCompletions(t, "1", &fourslash.CompletionsExpectedList{
		IsIncomplete: false,
		ItemDefaults: &fourslash.CompletionsExpectedItemDefaults{
			CommitCharacters: &DefaultCommitCharacters,
			EditRange:        Ignored,
		},
		Items: &fourslash.CompletionsExpectedItems{
			Includes: []fourslash.CompletionsExpectedItem{
				&lsproto.CompletionItem{
					Label:    "bar",
					SortText: new(string(ls.ObjectLiteralPropertySortText(ls.SortTextLocationPriority, "bar"))),
				},
				&lsproto.CompletionItem{
					Label:      "bar",
					InsertText: new("bar() {\n    $0\n},"),
					SortText:   new(string(ls.SortBelow(ls.ObjectLiteralPropertySortText(ls.SortTextLocationPriority, "bar")))),
					Data: &lsproto.CompletionItemData{
						Source: "ObjectLiteralMethodSnippet/",
					},
					InsertTextFormat: new(lsproto.InsertTextFormatSnippet),
					LabelDetails: &lsproto.CompletionItemLabelDetails{
						Detail: new("()"),
					},
				},
			},
		},
		UserPreferences: &lsutil.UserPreferences{IncludeCompletionsWithObjectLiteralMethodSnippets: core.TSTrue},
	})
}
