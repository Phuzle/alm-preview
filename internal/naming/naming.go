// Package naming turns folders and project names into the slugs, compose
// project names and hostnames described in PLAN.md section 5.
package naming

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

// MaxSlug is the longest slug Slugify returns. Hostnames put the slug in a
// label of its own (63 bytes at most); keeping it short leaves the compose
// project name and container names readable.
const MaxSlug = 24

// Domain is the ending every preview hostname uses.
const Domain = "localhost"

var (
	nonDNS   = regexp.MustCompile(`[^a-z0-9]+`)
	labelRe  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	serviceR = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)
)

// Slugify makes a DNS-safe label from a folder or branch name: lower case,
// runs of other characters become one dash, no dash at either end. A name
// longer than MaxSlug is cut and gets four hex digits of its hash, so two long
// names that share a start stay apart.
func Slugify(name string) string {
	s := strings.Trim(nonDNS.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if s == "" {
		s = "preview"
	}
	if len(s) > MaxSlug {
		sum := sha256.Sum256([]byte(name))
		s = strings.TrimRight(s[:MaxSlug-5], "-") + "-" + hex.EncodeToString(sum[:])[:4]
	}
	return s
}

// ValidLabel reports whether s can be one label of a hostname.
func ValidLabel(s string) bool { return labelRe.MatchString(s) }

// ValidService reports whether s works as a service name in a manifest: a
// short DNS label.
func ValidService(s string) bool { return serviceR.MatchString(s) }

// CheckSlug says why a slug given with --name can't be used.
func CheckSlug(s string) error {
	if !ValidLabel(s) {
		return fmt.Errorf("%q isn't a valid name: use lower-case letters, digits and dashes", s)
	}
	if len(s) > 40 {
		return fmt.Errorf("%q is too long: 40 characters at most", s)
	}
	if s == ReservedSlug {
		return fmt.Errorf("%q is reserved for the project's own proxy group: pick another name", s)
	}
	return nil
}

// ID is a preview's ID: PROJECT/SLUG.
func ID(project, slug string) string { return project + "/" + slug }

// SplitID splits PROJECT/SLUG.
func SplitID(id string) (project, slug string, ok bool) {
	project, slug, ok = strings.Cut(id, "/")
	return project, slug, ok && project != "" && slug != ""
}

// ComposeProject is the compose project name: pv-PROJECT-SLUG.
func ComposeProject(project, slug string) string { return "pv-" + project + "-" + slug }

// ImageTag is the image tag a preview builds: its slug.
func ImageTag(slug string) string { return slug }

// Host is the hostname of a preview's service. The public service gets
// SLUG.PROJECT.localhost, the others SERVICE.SLUG.PROJECT.localhost.
func Host(project, slug, service string, public bool) string {
	if public {
		return slug + "." + project + "." + Domain
	}
	return service + "." + slug + "." + project + "." + Domain
}

// CurrentHost is the fixed address `pv use` points: PROJECT.localhost.
func CurrentHost(project string) string { return project + "." + Domain }

// URL is the https URL of a hostname.
func URL(host string) string { return "https://" + host }

// Group is the alm proxy group of a preview's own links: its compose project
// name, pv-PROJECT-SLUG.
func Group(project, slug string) string { return ComposeProject(project, slug) }

// ProjectGroup is the alm proxy group of a project's fixed address and its
// route rules: pv-PROJECT-current. The slug "current" is reserved for it.
func ProjectGroup(project string) string { return "pv-" + project + "-current" }

// ReservedSlug is the slug no preview may have.
const ReservedSlug = "current"

// SharedNetwork is the Docker network shared services and their users join.
const SharedNetwork = "alm-pv-shared"

// Alias is a service's name on the shared network: SERVICE.PROJECT-SLUG.
func Alias(project, slug, service string) string {
	return service + "." + project + "-" + slug
}
