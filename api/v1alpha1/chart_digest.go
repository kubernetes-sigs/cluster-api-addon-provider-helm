/*
Copyright The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

import (
	"regexp"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/pkg/errors"
)

var chartDigestRegexp = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

// SplitChartDigest splits a version given as version@digest, e.g. 1.2.3@sha256:..., which pins the chart to that digest.
// A pinned version must be exact, since the chart that is pulled is checked against it.
func SplitChartDigest(version string) (string, string, error) {
	version, digest, pinned := strings.Cut(version, "@")
	if !pinned {
		return version, "", nil
	}
	if !chartDigestRegexp.MatchString(digest) {
		return "", "", errors.Errorf("chart digest %q must be sha256: followed by 64 lowercase hex characters", digest)
	}
	if _, err := semver.StrictNewVersion(strings.TrimPrefix(version, "v")); err != nil {
		return "", "", errors.Errorf("version %q must be an exact version such as 1.2.3 to be pinned to a digest", version)
	}

	return version, digest, nil
}
