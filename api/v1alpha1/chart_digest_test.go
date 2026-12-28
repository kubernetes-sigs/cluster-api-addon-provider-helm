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
	"context"
	"strings"
	"testing"

	. "github.com/onsi/gomega"
)

func TestSplitChartDigest(t *testing.T) {
	t.Parallel()

	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testCases := []struct {
		name        string
		version     string
		wantVersion string
		wantDigest  string
		wantErr     bool
	}{
		{name: "no version"},
		{name: "version", version: "1.2.3", wantVersion: "1.2.3"},
		{name: "version range", version: "^1.2.0", wantVersion: "^1.2.0"},
		{name: "version and digest", version: "1.2.3@" + digest, wantVersion: "1.2.3", wantDigest: digest},
		{name: "v prefix and digest", version: "v3.31.4@" + digest, wantVersion: "v3.31.4", wantDigest: digest},
		{name: "prerelease and digest", version: "1.2.3-rc.1@" + digest, wantVersion: "1.2.3-rc.1", wantDigest: digest},
		{name: "empty digest", version: "1.2.3@", wantErr: true},
		{name: "short digest", version: "1.2.3@sha256:abc", wantErr: true},
		{name: "upper case digest", version: "1.2.3@" + strings.ToUpper(digest), wantErr: true},
		{name: "other algorithm", version: "1.2.3@sha512:" + digest[len("sha256:"):], wantErr: true},
		{name: "no version with digest", version: "@" + digest, wantErr: true},
		{name: "range and digest", version: "^1.2.0@" + digest, wantErr: true},
		{name: "partial version and digest", version: "1.2@" + digest, wantErr: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)
			version, digest, err := SplitChartDigest(tc.version)
			if tc.wantErr {
				g.Expect(err).To(HaveOccurred())

				return
			}
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(version).To(Equal(tc.wantVersion))
			g.Expect(digest).To(Equal(tc.wantDigest))
		})
	}
}

func TestProxyWebhooksValidateVersion(t *testing.T) {
	t.Parallel()

	const repoURL = "https://charts.example.com"
	pinned := "1.2.3@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testCases := []struct {
		name      string
		version   string
		expectErr bool
	}{
		{name: "pinned version is allowed", version: pinned},
		{name: "range is allowed", version: "^1.2.0"},
		{name: "range with digest is rejected", version: "^1.2.0@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", expectErr: true},
		{name: "malformed digest is rejected", version: "1.2.3@sha256:abc", expectErr: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)
			chart := &HelmChartProxy{Spec: HelmChartProxySpec{RepoURL: repoURL, Version: tc.version}}
			release := &HelmReleaseProxy{Spec: HelmReleaseProxySpec{RepoURL: repoURL, Version: tc.version}}

			_, chartCreateErr := (&helmChartProxyWebhook{}).ValidateCreate(context.Background(), chart)
			_, chartUpdateErr := (&helmChartProxyWebhook{}).ValidateUpdate(context.Background(), chart.DeepCopy(), chart)
			_, releaseCreateErr := (&helmReleaseProxyWebhook{}).ValidateCreate(context.Background(), release)
			_, releaseUpdateErr := (&helmReleaseProxyWebhook{}).ValidateUpdate(context.Background(), release.DeepCopy(), release)
			for _, err := range []error{chartCreateErr, chartUpdateErr, releaseCreateErr, releaseUpdateErr} {
				if tc.expectErr {
					g.Expect(err).To(HaveOccurred())
				} else {
					g.Expect(err).NotTo(HaveOccurred())
				}
			}
		})
	}
}
