//go:build !darwin && !linux

package rustrush

import "errors"

func snapshotAssessmentProject(root, destination, fixture string, includesSource func(string) bool, includeGoVendor bool) error {
	return errors.New("automatic assessment currently requires macOS or Linux for race-safe project snapshots")
}
