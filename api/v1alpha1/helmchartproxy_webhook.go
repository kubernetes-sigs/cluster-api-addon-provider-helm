/*
Copyright 2022 The Kubernetes Authors.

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
	"fmt"
	"net/url"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
	ctrl "sigs.k8s.io/controller-runtime"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// log is for logging in this package.
var helmchartproxylog = logf.Log.WithName("helmchartproxy-resource")

func (r *HelmChartProxy) SetupWebhookWithManager(mgr ctrl.Manager) error {
	w := new(helmChartProxyWebhook)

	return ctrl.NewWebhookManagedBy(mgr, r).
		WithDefaulter(w).
		WithValidator(w).
		Complete()
}

//+kubebuilder:webhook:path=/mutate-addons-cluster-x-k8s-io-v1alpha1-helmchartproxy,mutating=true,failurePolicy=fail,sideEffects=None,groups=addons.cluster.x-k8s.io,resources=helmchartproxies,verbs=create;update,versions=v1alpha1,name=helmchartproxy.kb.io,admissionReviewVersions=v1

type helmChartProxyWebhook struct{}

var (
	_ admission.Validator[*HelmChartProxy] = &helmChartProxyWebhook{}
	_ admission.Defaulter[*HelmChartProxy] = &helmChartProxyWebhook{}
)

const helmTimeout = 10 * time.Minute

// Default implements admission.Defaulter so a webhook will be registered for the type.
func (*helmChartProxyWebhook) Default(_ context.Context, newObj *HelmChartProxy) error {
	helmchartproxylog.Info("default", "name", newObj.Name)

	if newObj.Spec.ReleaseNamespace == "" {
		newObj.Spec.ReleaseNamespace = "default"
	}

	if newObj.Spec.Options.Atomic {
		newObj.Spec.Options.Wait = true
	}

	// Note: timeout is also needed to ensure that Spec.Options.Wait works.
	if newObj.Spec.Options.Timeout == nil {
		newObj.Spec.Options.Timeout = &metav1.Duration{Duration: helmTimeout}
	}

	return nil
}

//+kubebuilder:webhook:path=/validate-addons-cluster-x-k8s-io-v1alpha1-helmchartproxy,mutating=false,failurePolicy=fail,sideEffects=None,groups=addons.cluster.x-k8s.io,resources=helmchartproxies,verbs=create;update,versions=v1alpha1,name=vhelmchartproxy.kb.io,admissionReviewVersions=v1

// ValidateCreate implements admission.Validator so a webhook will be registered for the type.
func (*helmChartProxyWebhook) ValidateCreate(_ context.Context, newObj *HelmChartProxy) (admission.Warnings, error) {
	helmchartproxylog.Info("validate create", "name", newObj.Name)

	if err := isUrlValid(newObj.Spec.RepoURL); err != nil {
		return nil, err
	}
	if allErrs := validateSecretReferences(nil, newObj); len(allErrs) > 0 {
		return nil, apierrors.NewInvalid(GroupVersion.WithKind("HelmChartProxy").GroupKind(), newObj.Name, allErrs)
	}

	return nil, nil
}

// ValidateUpdate implements admission.Validator so a webhook will be registered for the type.
func (*helmChartProxyWebhook) ValidateUpdate(_ context.Context, oldObj, newObj *HelmChartProxy) (admission.Warnings, error) {
	var allErrs field.ErrorList

	helmchartproxylog.Info("validate update", "name", newObj.Name)

	if err := isUrlValid(newObj.Spec.RepoURL); err != nil {
		allErrs = append(allErrs,
			field.Invalid(field.NewPath("spec", "RepoURL"),
				newObj.Spec.ReleaseNamespace, err.Error()),
		)
	}
	allErrs = append(allErrs, validateSecretReferences(oldObj, newObj)...)

	if newObj.Spec.ReconcileStrategy != oldObj.Spec.ReconcileStrategy {
		allErrs = append(allErrs,
			field.Invalid(field.NewPath("spec", "ReconcileStrategy"),
				newObj.Spec.ReconcileStrategy, "field is immutable"),
		)
	}

	if len(allErrs) > 0 {
		return nil, apierrors.NewInvalid(GroupVersion.WithKind("HelmChartProxy").GroupKind(), newObj.Name, allErrs)
	}

	return nil, nil
}

// ValidateDelete implements admission.Validator so a webhook will be registered for the type.
func (*helmChartProxyWebhook) ValidateDelete(_ context.Context, obj *HelmChartProxy) (admission.Warnings, error) {
	helmchartproxylog.Info("validate delete", "name", obj.Name)

	// TODO(user): fill in your validation logic upon object deletion.
	return nil, nil
}

// isUrlValid returns an error unless repoURL is an absolute HTTPS or OCI URL.
func isUrlValid(repoURL string) error {
	parsedURL, err := url.ParseRequestURI(repoURL)
	if err != nil {
		return fmt.Errorf("specified repoURL %s is not valid: %w", repoURL, err)
	}

	switch strings.ToLower(parsedURL.Scheme) {
	case "https":
	case "oci":
		if !strings.HasPrefix(repoURL, "oci://") {
			return fmt.Errorf("specified repoURL %s must use the lowercase oci scheme", repoURL)
		}
	default:
		return fmt.Errorf("specified repoURL %s uses unsupported scheme %q; supported schemes are https and oci", repoURL, parsedURL.Scheme)
	}

	if parsedURL.Hostname() == "" {
		return fmt.Errorf("specified repoURL %s must include a host", repoURL)
	}

	return nil
}

// validateSecretReferences restricts new or changed Secret references to the proxy's
// namespace. Unchanged legacy references are allowed so updates and deletion can proceed.
func validateSecretReferences(oldObj, newObj *HelmChartProxy) field.ErrorList {
	var allErrs field.ErrorList
	var oldCredentials *Credentials
	var oldTLSConfig *TLSConfig
	if oldObj != nil {
		oldCredentials = oldObj.Spec.Credentials
		oldTLSConfig = oldObj.Spec.TLSConfig
	}

	if credentials := newObj.Spec.Credentials; credentials != nil &&
		credentials.Secret.Namespace != "" &&
		credentials.Secret.Namespace != newObj.Namespace &&
		(oldCredentials == nil || credentials.Secret != oldCredentials.Secret) {
		allErrs = append(allErrs, field.Invalid(
			field.NewPath("spec", "credentials", "secret", "namespace"),
			credentials.Secret.Namespace,
			"must be empty or match metadata.namespace",
		))
	}

	if tlsConfig := newObj.Spec.TLSConfig; tlsConfig != nil &&
		tlsConfig.CASecretRef != nil &&
		tlsConfig.CASecretRef.Namespace != "" &&
		tlsConfig.CASecretRef.Namespace != newObj.Namespace &&
		(oldTLSConfig == nil || oldTLSConfig.CASecretRef == nil ||
			*tlsConfig.CASecretRef != *oldTLSConfig.CASecretRef) {
		allErrs = append(allErrs, field.Invalid(
			field.NewPath("spec", "tlsConfig", "caSecret", "namespace"),
			tlsConfig.CASecretRef.Namespace,
			"must be empty or match metadata.namespace",
		))
	}

	if tlsConfig := newObj.Spec.TLSConfig; tlsConfig != nil &&
		tlsConfig.ClientCertSecretRef != nil &&
		tlsConfig.ClientCertSecretRef.Namespace != "" &&
		tlsConfig.ClientCertSecretRef.Namespace != newObj.Namespace &&
		(oldTLSConfig == nil || oldTLSConfig.ClientCertSecretRef == nil ||
			*tlsConfig.ClientCertSecretRef != *oldTLSConfig.ClientCertSecretRef) {
		allErrs = append(allErrs, field.Invalid(
			field.NewPath("spec", "tlsConfig", "clientCertSecret", "namespace"),
			tlsConfig.ClientCertSecretRef.Namespace,
			"must be empty or match metadata.namespace",
		))
	}

	return allErrs
}
