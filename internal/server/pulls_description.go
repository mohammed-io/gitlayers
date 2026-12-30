package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"net/http"
	"net/url"
	"strings"
)

// GitHub caps pull request bodies at 65536 characters.
const pullDescriptionMaxChars = 65536

type pullDescriptionRequest struct {
	URL          string  `json:"url"`
	Body         *string `json:"body"`
	ExpectedBody *string `json:"expectedBody"`
}

type pullDescriptionResponse struct {
	Body     string   `json:"body"`
	Warnings []string `json:"warnings,omitempty"`
}

type pullDescriptionConflictResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
	Body  string `json:"body"`
}

// pullDescriptionConflictError means GitHub's current body no longer matches
// the body the caller edited from. Nothing is written in that case.
type pullDescriptionConflictError struct {
	current string
}

func (e *pullDescriptionConflictError) Error() string {
	return "pull request description changed on GitHub since it was loaded"
}

// handlePullDescription edits a PR body on GitHub only when the current body
// still equals expectedBody. The request is a no-op on conflict (409).
func (s *Server) handlePullDescription(r *web.Request) *web.Response {
	var req pullDescriptionRequest
	if err := decodePullJSON(r, &req); err != nil {
		return writePullError(err)
	}
	target, err := parsePullTarget(req.URL)
	if err != nil {
		return writePullError(err)
	}
	if target.Kind != "pull" {
		return writePullError(newPullClientError(http.StatusBadRequest, "invalid_url", "description edits require a pull request URL: github.com/{owner}/{repo}/pull/{number}"))
	}
	if err := validatePullDescriptionRequest(r.Context(), req); err != nil {
		return writePullError(err)
	}
	provider, err := s.pullProvider()
	if err != nil {
		return writePullError(err)
	}
	updated, warnings, err := s.updatePullDescription(r.Context(), provider, target, *req.ExpectedBody, *req.Body)
	var conflict *pullDescriptionConflictError
	if errors.As(err, &conflict) {
		return jsonResponse(http.StatusConflict, pullDescriptionConflictResponse{
			Error: conflict.Error(),
			Code:  "conflict",
			Body:  conflict.current,
		})
	}
	if err != nil {
		return writePullError(err)
	}
	return jsonResponse(http.StatusOK, pullDescriptionResponse{Body: updated, Warnings: warnings})
}

func validatePullDescriptionRequest(ctx context.Context, req pullDescriptionRequest) error {
	failure, err := validateBoundFields(ctx, &req,
		rule.Field(&req.Body, requiredValueRule{message: "body is required"}),
		rule.Field(&req.ExpectedBody, requiredValueRule{message: "expectedBody is required"}),
	)
	if err != nil {
		return err
	}
	if failure != nil {
		return newPullClientError(http.StatusBadRequest, "invalid_request", failure.Messages[0])
	}
	failure, err = validateBoundFields(ctx, &req,
		rule.Field(&req.Body, maxRunesRule{
			max:     pullDescriptionMaxChars,
			message: fmt.Sprintf("pull request description exceeds %d characters", pullDescriptionMaxChars),
		}),
	)
	if err != nil {
		return err
	}
	if failure != nil {
		return newPullClientError(http.StatusUnprocessableEntity, "validation", failure.Messages[0])
	}
	return nil
}

// updatePullDescription reads the current body, refuses to overwrite a body
// that differs from expected, then writes next. Saved manifests for the same
// PR are refreshed after a successful write; their failures are warnings
// because the GitHub write has already happened.
func (s *Server) updatePullDescription(ctx context.Context, provider PullProvider, target PullTarget, expected, next string) (string, []string, error) {
	current, err := provider.GetPullRequest(ctx, target.Owner, target.Repo, target.Number)
	if err != nil {
		return "", nil, err
	}
	if current.Description != expected {
		return "", nil, &pullDescriptionConflictError{current: current.Description}
	}
	updated, err := provider.UpdatePullDescription(ctx, target.Owner, target.Repo, target.Number, next)
	if err != nil {
		return "", nil, err
	}
	return updated, s.refreshPullManifestDescriptions(target, updated), nil
}

func samePullTarget(a, b PullTarget) bool {
	return strings.EqualFold(a.Owner, b.Owner) && strings.EqualFold(a.Repo, b.Repo) && a.Number == b.Number
}

func (s *Server) refreshPullManifestDescriptions(target PullTarget, description string) []string {
	rows, err := s.store.db.ListProjects()
	if err != nil {
		return []string{"saved pull projects could not be listed: " + err.Error()}
	}
	var warnings []string
	for _, row := range rows {
		manifest, ok := readPullProjectManifest(row.Path)
		if !ok || !samePullTarget(manifest.Target, target) {
			continue
		}
		manifest.Pull.Description = description
		if err := writePullManifest(row.Path, manifest); err != nil {
			warnings = append(warnings, fmt.Sprintf("saved pull project %s could not be refreshed: %s", row.ID, err))
		}
	}
	return warnings
}

func encodePullDescriptionPayload(body string) ([]byte, error) {
	return json.Marshal(map[string]string{"body": body})
}

func decodePullDescriptionResponse(data []byte) (string, error) {
	var raw ghPull
	if err := unmarshalPullJSON(data, &raw); err != nil {
		return "", err
	}
	return raw.Body, nil
}

func pullDescriptionEndpoint(owner, repo string, number int) string {
	return fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(repo), number)
}

// UpdatePullDescription PATCHes the PR body via the REST API (token auth).
func (p *gitHubAPIProvider) UpdatePullDescription(ctx context.Context, owner, repo string, number int, body string) (string, error) {
	payload, err := encodePullDescriptionPayload(body)
	if err != nil {
		return "", newPullClientError(http.StatusInternalServerError, "encode_error", "encode pull description: "+err.Error())
	}
	data, err := p.apiCall(ctx, http.MethodPatch, pullDescriptionEndpoint(owner, repo, number), nil, pullJSONAccept, maxPullJSONBytes, payload)
	if err != nil {
		return "", err
	}
	return decodePullDescriptionResponse(data)
}

// UpdatePullDescription PATCHes the PR body via `gh api`, sending the JSON
// payload on stdin.
func (p *ghCLIProvider) UpdatePullDescription(ctx context.Context, owner, repo string, number int, body string) (string, error) {
	payload, err := encodePullDescriptionPayload(body)
	if err != nil {
		return "", newPullClientError(http.StatusInternalServerError, "encode_error", "encode pull description: "+err.Error())
	}
	data, err := p.apiCall(ctx, http.MethodPatch, pullDescriptionEndpoint(owner, repo, number), nil, pullJSONAccept, maxPullJSONBytes, payload)
	if err != nil {
		return "", err
	}
	return decodePullDescriptionResponse(data)
}
