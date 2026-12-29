# Install on Kubernetes

The official Helm chart deploys the bundled Nginx UI container, including its
own Nginx instance. It is an application deployment, not a Kubernetes Ingress
Controller.

```mermaid
flowchart TB
  accTitle: What the chart deploys
  accDescr: Requests go through an optional Ingress and the Service to one pod. In the pod, Nginx on port 80 passes them to Nginx UI on port 9000. Two persistent volume claims hold /etc/nginx and /etc/nginx-ui.
  B["Browser"] --> I["Ingress<br/>optional"] --> S["Service<br/>:80"] --> N
  subgraph P["Pod"]
    N["Nginx<br/>:80"] --> U["Nginx UI<br/>:9000"]:::ui
  end
  N --- V1[("PVC<br/>/etc/nginx")]
  U --- V2[("PVC<br/>/etc/nginx-ui")]
```

## Requirements

- Kubernetes 1.25 or newer
- Helm 3
- A default StorageClass, or existing PersistentVolumeClaims
- At least 2 GiB of persistent storage for the default configuration

Nginx UI is a single-writer workload. The chart enforces one replica and uses a
`Recreate` deployment strategy so two pods never write the same configuration
or SQLite database concurrently.

## Install from the self-hosted repository

```shell
helm repo add nginx-ui https://cloud.nginxui.com/helm
helm repo update nginx-ui
helm install nginx-ui nginx-ui/nginx-ui \
  --namespace nginx-ui \
  --create-namespace \
  --set 'extraEnv[0].name=NGINX_UI_IGNORE_DOCKER_SOCKET' \
  --set-string 'extraEnv[0].value=true'
```

Wait for the Deployment and both PersistentVolumeClaims:

```shell
kubectl get deployment,pod,pvc -n nginx-ui
kubectl rollout status deployment/nginx-ui -n nginx-ui
```

For local access, forward the HTTP Service port:

```shell
kubectl port-forward -n nginx-ui service/nginx-ui 8080:80
```

Open `http://127.0.0.1:8080`. Read the one-time installation secret from the
persistent Nginx UI data volume within 10 minutes after the start of the pod:

```shell
kubectl exec -n nginx-ui deployment/nginx-ui -- \
  cat /etc/nginx-ui/.install_secret
```

## Ingress

The chart can create a standard Kubernetes Ingress that forwards to the bundled
Nginx HTTP port:

```yaml
ingress:
  enabled: true
  className: nginx
  hosts:
    - host: nginx-ui.example.com
      paths:
        - path: /
          pathType: Prefix
  tls:
    - secretName: nginx-ui-tls
      hosts:
        - nginx-ui.example.com
```

Save the values as `values.yaml` and install with `--values values.yaml`. The
Ingress Controller and TLS Secret must already exist in the cluster.

## Persistence

The chart creates and retains these claims by default:

| Claim | Container path | Purpose |
| --- | --- | --- |
| `nginx` | `/etc/nginx` | Bundled Nginx configuration |
| `nginxUI` | `/etc/nginx-ui` | Database, application settings, install secret, log index, and installed plugins |

An optional `www` claim mounts at `/var/www`. Set a StorageClass per claim with
`persistence.<name>.storageClass`, or reuse a pre-provisioned claim with
`persistence.<name>.existingClaim`.

Claims created by the chart carry `helm.sh/resource-policy: keep` by default.
Uninstalling the release therefore leaves user configuration and the database
intact. Delete retained claims manually only after backing up their contents.

## Environment variables

Set `extraEnv` to pass [environment variables](./env) to Nginx UI:

```yaml
extraEnv:
  - name: NGINX_UI_IGNORE_DOCKER_SOCKET
    value: "true"
```

A pod has no Docker socket. This variable turns off the functions that need it. Without it, the missing socket fails the
system check and blocks the install wizard.

## Upgrade

```shell
helm repo update nginx-ui
helm upgrade nginx-ui nginx-ui/nginx-ui \
  --namespace nginx-ui \
  --reuse-values
```

The upgrade stops the old pod before it starts the new one, so Nginx is not
available for a short time.

## Related

- [Getting started](./getting-started#finish-the-install-wizard)
- [Upgrade Nginx UI](./upgrade)
- [Back up and restore](./backup-restore)
