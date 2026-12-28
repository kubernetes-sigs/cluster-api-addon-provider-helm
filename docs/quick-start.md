# Quick Start

This quick start guide outlines the steps to install Cluster API Add-on Provider Helm to an existing Cluster API management cluster running on kind.

### 1. Install prerequisites

The prerequisites include:
- [Go](https://go.dev/dl/) 1.18
- [kustomize](https://kubectl.docs.kubernetes.io/installation/kustomize/)
- make
- [Docker](https://www.docker.com/)
- [Kind](https://kind.sigs.k8s.io/)
- [Kubectl](https://kubernetes.io/docs/tasks/tools/#kubectl)
- [clusterctl](https://cluster-api.sigs.k8s.io/user/quick-start.html#install-clusterctl)

You may need to install additional prerequisites to create a Cluster API management cluster.

### 2. Create a management cluster

Create a management cluster using kind.

### 3. Install Cluster API and CAAPH using clusterctl

Run `clusterctl init` with the `--addon helm` flag to include CAAPH when installing Cluster API. For example,

```
clusterctl init --infrastructure <your-infra> --addon helm
```

Note that this will only work starting from Cluster API/clusterctl version 1.5. For earlier versions, follow the alternative install steps below.

##### Alternative installation steps: 

Run the following command to clone the CAAPH repository into your Go src folder:

```bash
$ git clone git@github.com:kubernetes-sigs/cluster-api-addon-provider-helm.git ${GOPATH}/src/cluster-api-addon-provider-helm
```

From `src/cluster-api-addon-provider-helm` install the CRDs by running:

```bash
$ make install
```

Then, build the controller and push it to a container registry:

```bash
$ make docker-build docker-push REGISTRY=<my-registry>
```

Finally, deploy the controller and webhook to the management cluster:

```bash
$ make deploy REGISTRY=<my-registry>
```

### 4. Example: install `nginx-ingress` to the workload cluster

Add the label `nginxIngressChart: enabled` to the workload cluster, for example:

```yaml
apiVersion: cluster.x-k8s.io/v1beta1
kind: Cluster
metadata:
  name: my-cluster
  namespace: default
  labels:
    nginxIngressChart: enabled
spec:
  clusterNetwork:
    services:
      cidrBlocks:
      - 192.168.0.0/16
```

Then, from `src/cluster-api-addon-provider-helm` run:

```bash
$ kubectl apply -f config/samples/nginx-ingress.yaml
```

This will create a HelmChartProxy installing the `nginx-ingress` chart to the workload cluster. HelmChartProxy is the CRD that users interact with to

1. Specify a Helm chart to install
2. Determine which workload clusters to install the chart on
3. Configure the Helm chart values based on the workload cluster definition.

Here is a breakdown of the HelmChartProxy spec file we just applied:

```yaml
apiVersion: addons.cluster.x-k8s.io/v1alpha1
kind: HelmChartProxy
metadata:
  name: nginx-ingress
spec:
  clusterSelector:
    matchLabels:
      nginxIngressChart: enabled
  repoURL: https://helm.nginx.com/stable
  chartName: nginx-ingress
  options:
    waitForJobs: true
    wait: true
    timeout: 5m
    install:
      createNamespace: true
  valuesTemplate: |
    controller:
      name: "{{ .ControlPlane.metadata.name }}-nginx"
      nginxStatus:
        allowCidrs: 127.0.0.1,::1,{{ index .Cluster.spec.clusterNetwork.pods.cidrBlocks 0 }}
```

We use the `clusterSelector` to select the workload cluster to install the chart to. In this case, we install the chart to any workload cluster with the label `nginxIngressChart: enabled` found in the same namespace as `HelmChartProxy` resource. To provide specific namespace to install the chart to set `spec.namespace` field.

The `repoURL` and `chartName` are used to specify the chart to install.
User shall specify chart-path `oci://repo-url/chart-name` as `repoURL: oci://repo-url` and `chartName: chart-name` in HCP CR. This format is consistent with other types of charts as well (e.g. `https://repo-url/chart-name` as `repoURL: https://repo-url` and `chartName: chart-name`).
To pin the chart by digest, write the `version` as `<version>@sha256:<digest>`, with an exact version. An OCI chart is then pulled by its digest alone and its version is checked. For an HTTP repository the digest is the sha256 of the chart archive, written with the `sha256:` prefix, and an archive that has been replaced fails until you update the pin.
The `valuesTemplate` is used to specify the values to use when installing the chart. It supports Go templating, and here we set `controller.name` to the name of the selected cluster + `-nginx`. We also set `controller.nginxStatus.allowCidrs` to include the first entry in the workload cluster's pod CIDR blocks.

Helm options like `wait`, `skipCrds`, `timeout`, `waitForJobs`, etc. can be specified with `options` field as shown in above mentioned example, to control behaviour of helm operations(Install, Upgrade, Delete, etc). Please check CRD spec for all supported helm options and its behaviour.

#### 4.1 Using a private OCI registry using credentials stored in a secret

If you are using a private OCI registry, you will need to create a secret containing the credentials to access the registry. You can use the ``helm login`` command to create the secret. For example:

```bash
$ HELM_REGISTRY_CONFIG=/tmp/oci-creds.json helm login <my-registry>
```

Then, create a secret containing the credentials:

```bash
$ kubectl create secret generic oci-creds --from-file=/tmp/oci-creds.json -n default
```

You can then use your OCI registry by setting the `repoURL` to `oci://<my-registry>` and the credentials secret reference to `oci-creds`. For example:

```yaml
spec:
  repoURL: oci://<my-registry>
  credentials:
    key: config.json
    secret:
      name: oci-creds
```

The credentials Secret is resolved in the same namespace as the `HelmChartProxy`.
Credential and CA Secret references must omit the namespace or use the `HelmChartProxy` namespace.

After an upgrade, unchanged legacy cross-namespace references do not block metadata updates or finalizer removal.
New or changed references must use the proxy namespace, and Secrets are always read from that namespace, even for legacy references.

Before upgrading, copy any registry credential or CA Secrets stored in another namespace (such as `caaph-system`) into each referencing `HelmChartProxy`'s namespace.
Preserve the Secret names and data keys: the configured `credentials.key` for registry credentials and `ca.crt` for CA certificates.
Update explicit Secret-reference namespaces to the proxy namespace, or omit them.
Without these namespace-local Secrets, reconciliation will fail after upgrading because cross-namespace Secret lookup is no longer supported.

Note that in this case the credentials in the secret must be stored in a file named `config.json` at the root of the secret, e.g:

```yaml
kind: Secret
apiVersion: v1
metadata:
  name: oci-creds
  namespace: default
  data:
    config.json: <base64-encoded-credentials>
  type: Opaque
```

### 5. Verify that the chart was installed

Run the following command to verify that the HelmChartProxy is ready. The output should be similar to the following

```bash
$ kubectl get helmchartproxies
NAME            READY   REASON
nginx-ingress   True
```

The status of `nginx-ingress` should also look similar to the following. The `Ready` conditions signify that the chart was installed successfully, and the list of `matchingClusters` indicates which workload Clusters were selected by the `clusterSelector`, in this case it happens to be named `default-23995`.

```yaml
status:
conditions:
- lastTransitionTime: "2022-10-07T22:18:12Z"
  status: "True"
  type: Ready
- lastTransitionTime: "2022-10-07T22:18:12Z"
  status: "True"
  type: HelmReleaseProxiesReady
- lastTransitionTime: "2022-10-07T22:16:36Z"
  status: "True"
  type: HelmReleaseProxySpecsUpToDate
matchingClusters:
- apiVersion: cluster.x-k8s.io/v1beta1
  kind: Cluster
  name: default-23995
  namespace: default
```

Additionally, there is a second CRD called HelmReleaseProxy. While a HelmChartProxy is used to specify which Clusters to install a chart to, a single HelmReleaseProxy maintains an inventory of Helm releases managed by CAAPH.

Run the following command to verify that the HelmReleaseProxy is ready which should produce an output similar to the following:

```bash
$ kubectl get helmreleaseproxies
NAME                                CLUSTER         READY   REASON   STATUS     REVISION   NAMESPACE
nginx-ingress-default-23995-828jp   default-23995   True             deployed   1
```

The spec of the HelmReleaseProxy should look as follows:

```yaml
spec:
  chartName: nginx-ingress
  clusterRef:
    apiVersion: cluster.x-k8s.io/v1beta1
    kind: Cluster
    name: default-23995
    namespace: default
  namespace: default
  releaseName: nginx-ingress-1665181073
  repoURL: https://helm.nginx.com/stable
  values: |
    controller:
      name: "default-23995-nginx"
      nginxStatus:
        allowCidrs: 127.0.0.1,::1,192.168.0.0/16
```

Notice that a release name is generated for us, and the Go template we specified in `valuesTemplate` has been replaced with the actual values from the Cluster definition.

### 6. Uninstall `nginx-ingress` from the workload cluster

Remove the label `nginxIngressChart: enabled` from the workload cluster. On the next reconciliation, the HelmChartProxy will notice that the workload cluster no longer matches the `clusterSelector` and will delete the HelmReleaseProxy associated with the Cluster and uninstall the chart.

When you run the following command, you should see that the HelmReleaseProxy no longer exists.

```bash
$ kubectl get helmreleaseproxies
No resources found in default namespace.
```

Additionally, the HelmChartProxy status will show that no Clusters are matching in the `matchingClusters` list.

```yaml
status:
  conditions:
  - lastTransitionTime: "2022-10-07T23:35:09Z"
    status: "True"
    type: Ready
  - lastTransitionTime: "2022-10-07T23:35:09Z"
    status: "True"
    type: HelmReleaseProxiesReady
  - lastTransitionTime: "2022-10-07T23:31:49Z"
    status: "True"
    type: HelmReleaseProxySpecsUpToDate
  matchingClusters: []
```

### 7. Uninstall CAAPH

To uninstall CAAPH, run the following command from `src/cluster-api-addon-provider-helm`:

```bash
$ make undeploy
```
