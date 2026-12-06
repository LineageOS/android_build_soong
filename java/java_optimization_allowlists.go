package java

var (
	// DO NOT ADD TO THIS LIST! It is only introduced as a temporary solution to
	// ease optimization enforcement for the entire platform.
	// TODO(b/432031691): Remove this exemption list after upgrading all targets
	// to use full optimization.
	aospLegacyOptimizationRequirementExemptionAllowlist = map[string]bool{
		"CarDistantDisplaySystemUI":  true, // b/500717057
		"CarLauncher":                true, // b/500717057
		"CarSystemUI":                true, // b/500717057
		"ClockworkCredentialManager": true, // b/499061452
		"CredentialManager":          true, // b/499061452
		"QuickAccessWallet":          true,
		"Launcher3QuickStep":         true,
		"ThemePicker":                true,
		"VirtualGamepad":             true,
	}

	// Union of aosp and internal allowlists
	LegacyOptimizationRequirementExemptionAllowlist = map[string]bool{}
)

func init() {
	for k, v := range aospLegacyOptimizationRequirementExemptionAllowlist {
		LegacyOptimizationRequirementExemptionAllowlist[k] = v
	}
}
