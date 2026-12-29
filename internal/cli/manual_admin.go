package cli

func administrativeManual(name string, m manual) manual {
	m.Rules = []string{
		"Preview with --dry-run and no write flags. The preview is local and requires no credentials.",
		"A real write is outside a Play edit. Use --confirm with the exact package and review the plan before proceeding.",
		"Exit 7 indicates an uncertain outcome. Verify the result in the relevant console before retrying.",
	}
	m.Output = map[string]string{
		"packageName": "Target application ID.",
		"planId":      "Digest for --expect. Recompute and review if the input changes.",
		"requires":    "Authorization arguments for a real operation, returned by the preview.",
	}
	switch name {
	case "setup":
		m.Usage = []string{
			"gpcli setup [-m FILE|-] --developer-id ID --service-account EMAIL --dry-run [options]",
			"gpcli setup [-m FILE|-] --developer-id ID --service-account EMAIL --confirm PACKAGE --expect PLAN_ID [options]",
		}
		m.Effect = "Administrative write. May invite the service account and add app permissions. Cloud provisioning is opt-in. Completed steps persist after a later failure."
		m.States = []string{"previewed", "configured", "unchanged"}
		m.Rules = append(m.Rules,
			"An existing manifest determines the app and permissions. The referenced release files are unnecessary for setup.",
			"Use a numeric developer account ID and a user-managed service account. Keep every preview flag except --dry-run. Supply --expect with the preview planId.",
			"Production publishing access requires --allow-production. --grant-content requests permission for Data safety.",
			"With --provision-cloud, use an existing project and Cloud administrator credentials. gpcli enables Android Publisher and IAM APIs and creates or reuses the account. It creates no keys or Cloud IAM roles.",
			"After setup switch to the publisher identity and verify access with doctor --online.")
		m.Output["permissions"] = "App-level grants requested for this manifest. Existing grants are preserved."
		m.Output["changes"] = "Completed actions. Check error.details.completedSteps on failure."
		m.Output["accessState"] = "ACCESS_GRANTED or INVITED. Check whether the invitation needs action."
		m.Output["cloud"] = "Target Cloud project and services if requested."
		m.Examples = append(m.Examples,
			sample("Preview the optional Cloud configuration.", "setup", "-m", "gpcli.json", "--developer-id", "1234567890123456789", "--service-account", "publisher@my-project.iam.gserviceaccount.com", "--provision-cloud", "--dry-run", "--json"),
			sample("Apply a reviewed app-only grant.", "setup", "-m", "gpcli.json", "--developer-id", "1234567890123456789", "--service-account", "gpcli-agent@my-project.iam.gserviceaccount.com", "--confirm", examplePackage, "--expect", "PLAN_ID", "--json"))
		m.See = []string{"auth", "doctor", "manifest", "errors"}
	case "share":
		m.Usage = []string{
			"gpcli share --artifact FILE [--package PACKAGE] (--dry-run | --confirm PACKAGE) [--expect PLAN_ID]",
		}
		m.Effect = "A real run uploads the build to Internal App Sharing and creates a private link. Release tracks are unchanged."
		m.States = []string{"previewed", "shared"}
		m.Rules = append(m.Rules, "Use a prepared AAB or APK. The package is inferred from the Android manifest. --package verifies that it is the expected app.", "This is separate from the internal testing track. Keep the returned download URL private.")
		m.Output["artifact"] = "Local version, package and file digest."
		m.Output["downloadUrl"] = "Private Play installation link on success."
		m.Output["certificateFingerprint"] = "Certificate fingerprint if returned by Play."
		m.Examples = append(m.Examples, sample("Share a reviewed file.", "share", "--artifact", "demo.aab", "--confirm", examplePackage, "--expect", "PLAN_ID", "--json"))
		m.See = []string{"artifact", "auth", "errors"}
	case "data-safety":
		m.Usage = []string{
			"gpcli data-safety --package PACKAGE --csv FILE|- --dry-run",
			"gpcli data-safety --package PACKAGE --csv FILE|- --confirm PACKAGE --expect PLAN_ID",
		}
		m.Effect = "A real submission directly overwrites the app's Data safety declaration."
		m.States = []string{"previewed", "submitted"}
		m.Rules = append(m.Rules,
			"Use the owner's reviewed Play Console CSV with English headers and UTF-8 text. Supply - to read stdin.",
			"The first four columns are Question ID, Response ID, Response value and Answer requirement. Responses must be TRUE, FALSE or empty.",
			"gpcli checks structure, duplicates and some answer requirements. Verify every answer against the app and its SDKs. Never infer answers from Android permissions.",
			"Submission requires --expect with the reviewed dry-run planId. Supply the same CSV bytes.")
		m.Output["sha256"] = "Digest of the decoded CSV submitted to Google."
		m.Output["rows"] = "Number of rows after the header."
		m.Output["answered"] = "Number of TRUE and FALSE responses."
		m.Examples = append(m.Examples, sample("Submit a reviewed declaration.", "data-safety", "--package", examplePackage, "--csv", "data-safety.csv", "--confirm", examplePackage, "--expect", "PLAN_ID", "--json"))
		m.See = []string{"setup", "auth", "errors"}
	}
	return m
}
