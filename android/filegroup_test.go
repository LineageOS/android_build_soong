package android

import (
	"testing"
)

func TestFilegroupDefaults(t *testing.T) {
	bp := FixtureAddTextFile("p/Android.bp", `
		filegroup_defaults {
			name: "defaults",
			visibility: ["//x"],
		}
		filegroup {
			name: "foo",
			defaults: ["defaults"],
			visibility: ["//y"],
		}
	`)
	result := GroupFixturePreparers(
		PrepareForTestWithFilegroup,
		PrepareForTestWithDefaults,
		PrepareForTestWithVisibility,
		bp).RunTest(t)
	rules := effectiveVisibilityRules(result.Config, qualifiedModuleName{pkg: "p", name: "foo"})
	AssertDeepEquals(t, "visibility", []string{"//x", "//y"}, rules.Strings())
}

func TestFilegroupExtensions(t *testing.T) {
	bp := FixtureAddTextFile("Android.bp", `
		filegroup {
			name: "fg_inner",
			srcs: ["a.aidl", "b.proto"],
		}
		filegroup {
			name: "fg_outer",
			srcs: ["c.logtags", ":fg_inner", "d.txt"],
		}
	`)
	result := GroupFixturePreparers(
		PrepareForTestWithFilegroup,
		PrepareForTestWithFileExtension,
		bp).RunTest(t)

	// Verify fg_inner
	innerMod := result.ModuleForTests(t, "fg_inner", "").Module()
	innerInfo, ok := OtherModuleProvider(
		result.OtherModuleProviderAdaptor(), innerMod, FileExtensionInfoProvider)
	if !ok {
		t.Fatal("fg_inner did not provide FileExtensionInfo")
	}
	AssertDeepEquals(t, "fg_inner extensions", `{".aidl", ".proto"}`, innerInfo.Extensions.String())

	// Verify fg_outer
	outerMod := result.ModuleForTests(t, "fg_outer", "").Module()
	outerInfo, ok := OtherModuleProvider(
		result.OtherModuleProviderAdaptor(), outerMod, FileExtensionInfoProvider)
	if !ok {
		t.Fatal("fg_outer did not provide FileExtensionInfo")
	}
	AssertDeepEquals(
		t,
		"fg_outer extensions",
		`{".aidl", ".proto", ".logtags"}`,
		outerInfo.Extensions.String(),
	)
}
