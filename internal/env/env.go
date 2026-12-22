// Package env names every environment variable waas reads as its own
// setting. A flag that one defaults is read through Get, and the flag wins.
//
// The variables a CI sets about its run (GITHUB_*, CI_*) are not here: each
// is read by that CI's file in internal/ci, and nowhere else.
package env

import "os"

// The run, outside a CI waas knows (the plain CI); unset, git is asked.
const (
	// Repository is the repository's name, without its owner.
	Repository = "WAAS_REPOSITORY"
	// Slug is the repository's owner/name.
	Slug = "WAAS_SLUG"
	// Branch is the branch the run is for.
	Branch = "WAAS_BRANCH"
	// Commit is the commit the run is for.
	Commit = "WAAS_COMMIT"
	// Run is the run's number.
	Run = "WAAS_RUN"
	// RunID is the CI's id of the run.
	RunID = "WAAS_RUN_ID"
	// RunURL is the run's page.
	RunURL = "WAAS_RUN_URL"
	// Actor is who started the run.
	Actor = "WAAS_ACTOR"
	// CommitMessage is the commit's message.
	CommitMessage = "WAAS_COMMIT_MESSAGE"
)

// The secrets a plan and a delivery read, which the CI puts in their
// environment.
const (
	// ArtifactRegistry is where images go, registry/path: the service's
	// image is <it>/<service>.
	ArtifactRegistry = "ARTIFACT_REGISTRY"
	// GitToken reads and pushes the GitOps repository.
	GitToken = "GIT_TOKEN"
)

// Where waas reports, and how it signs in.
const (
	// Output is the dotenv file outputs go to in GitLab, declared as the
	// job's artifacts:reports:dotenv.
	Output = "WAAS_OUTPUT"
	// IDToken is the OIDC token where the CI can't be asked for one: in
	// GitLab an id_tokens entry the job declares, anywhere else set by hand.
	IDToken = "WAAS_ID_TOKEN"
	// GitHubToken reads the repository through GitHub's API: comparing
	// commits for promotion, and asking whether a push merged a pull
	// request.
	GitHubToken = "WAAS_GITHUB_TOKEN"
	// GitLabToken reads the project through GitLab's API, asking whether
	// a push is a merged merge request's; unset, its message is read.
	GitLabToken = "WAAS_GITLAB_TOKEN"
	// GitLabInclude is the file a GitLab child pipeline includes when
	// waas.yaml's gitlab.include names none: the GitLab
	// template's own deliver.yml.
	GitLabInclude = "WAAS_GITLAB_INCLUDE"
	// Settings are waas's settings, one path=value a line, as --set takes
	// them, under the flags': where the GitOps repository is, for a CI with no
	// inputs of its own to say so.
	Settings = "WAAS_SET"
	// SettingsFile is waas's settings file or directory, as -f names it, when
	// -f isn't given.
	SettingsFile = "WAAS_FILE"
	// TrivyCache is Trivy's cache directory, its vulnerability database,
	// for a CI to keep between runs; unset, Trivy's own.
	TrivyCache = "WAAS_TRIVY_CACHE"
	// Merged, true or false, says whether a push is a merged pull or merge
	// request's, instead of asking the CI.
	Merged = "WAAS_MERGED"
	// APIKey is the key of the endpoint deliveries are recorded to
	// (waas.yaml's dashboards.deliveries); unset, the CI's OIDC token is
	// sent.
	APIKey = "WAAS_API_KEY"
	// APIIDToken is the OIDC token sent to the endpoint, where the CI
	// can't be asked for one: in GitLab an id_tokens entry with aud
	// waas.
	APIIDToken = "WAAS_API_ID_TOKEN"
	// SlackWebhook is the Slack incoming webhook notices go to.
	SlackWebhook = "SLACK_WEBHOOK_URL"
)

// Get is key's value, or def when it is unset or empty.
func Get(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
