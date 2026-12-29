package cli

import (
	"regexp"
	"time"
)

const (
	serviceUsage = "https://serviceusage.googleapis.com/v1"
	iam          = "https://iam.googleapis.com/v1"
	projectAPI   = "https://cloudresourcemanager.googleapis.com/v1/projects/"
)

var (
	services      = []string{"androidpublisher.googleapis.com", "iam.googleapis.com"}
	operationName = regexp.MustCompile(`^operations/[a-zA-Z0-9][a-zA-Z0-9_.:~-]*$`)
)

func (c *client) enable(number, service string) (bool, error) {
	path := serviceUsage + "/projects/" + number + "/services/" + service
	current, err := c.get(path)
	if err != nil {
		return false, err
	}
	switch str(current, "state") {
	case "ENABLED":
		return false, nil
	case "DISABLED":
	default:
		return false, conflict("SERVICE_STATE", "Unexpected Cloud API state.", "").with("service", service)
	}
	op, err := c.call("POST", path+":enable", object{})
	if err != nil {
		return false, uncertain(err, "Cloud API enablement")
	}
	unknown := failure(exitUnknown, "OUTCOME_UNKNOWN", "Could not confirm Cloud API activation.", "Check the Cloud project and service state before retrying.").with("service", service)
	for attempt := 0; op["done"] != true; attempt++ {
		name := str(op, "name")
		if !operationName.MatchString(name) || attempt >= 45 {
			return false, unknown
		}
		if err = c.pause(c.ctx, 2*time.Second); err != nil {
			return false, unknown
		}
		op, err = c.get(serviceUsage + "/" + name)
		if err != nil {
			return false, unknown.with("cause", asFailure(err).Code)
		}
	}
	if op["error"] != nil {
		return false, failure(exitAPI, "CLOUD_SERVICE", "Cloud API activation failed.", "Check Service Usage permissions and the project’s API restrictions.").with("service", service)
	}
	return true, nil
}

func (p *provisioning) provision(c *client, projectID, accountID string) error {
	project, err := c.get(projectAPI + projectID)
	if err != nil {
		return err
	}
	number := str(project, "projectNumber")
	if str(project, "projectId") != projectID || !developerID.MatchString(number) {
		return conflict("PROJECT_MISMATCH", "Could not verify the intended Cloud project.", "")
	}
	for _, service := range services {
		enabled, err := c.enable(number, service)
		if err != nil {
			return err
		}
		if enabled {
			p.changes = append(p.changes, "enabled "+service)
		}
	}
	path := iam + "/projects/" + projectID + "/serviceAccounts"
	account, err := c.get(path + "/" + segment(p.email))
	if err != nil {
		if asFailure(err).Code != "NOT_FOUND" {
			return err
		}
		account, err = c.call("POST", path, object{"accountId": accountID, "serviceAccount": object{"displayName": "Google Play publisher"}})
		if err != nil {
			return uncertain(err, "service account creation")
		}
		p.changes = append(p.changes, "created service account")
	}
	if str(account, "email") != p.email || account["disabled"] == true {
		return conflict("ACCOUNT_MISMATCH", "Missing, disabled or unexpected service account.", "")
	}
	return nil
}
