# Troubleshooting lab

Failures produced on purpose against the kind cluster, with the command that
actually found the cause. Written from what happened, not from what should happen
— the surprises are marked.

Setup: `deploy/kind/cluster.yaml` (1 control-plane + 2 workers),
`helm install inventory deploy/helm/inventory -n inventory`.

## The reflex command set

```bash
kubectl -n inventory get pods                      # what state is it in
kubectl -n inventory describe pod <pod>            # Events at the bottom: why
kubectl -n inventory logs <pod> --previous         # the container that died
kubectl -n inventory get events --sort-by=.lastTimestamp
kubectl -n inventory rollout status deploy/<name>  # is the rollout stuck
kubectl top pods -n inventory                      # actual CPU/memory
```

`describe` answers "why can it not start"; `logs --previous` answers "why did it
die". Reaching for the wrong one wastes the first minute.

---

## 1. ImagePullBackOff

**Produced with:** `helm upgrade ... --set services.user-service.tag=v9-yok`

```
NAME                                      READY   STATUS         RESTARTS
inventory-user-service-689f74886d-r2sqz   0/1     ErrImagePull   0
```

**Found with** `kubectl describe pod`, in Events:

```
Warning  Failed  21s (x4 over 109s)  kubelet
  Failed to pull image "inventory/user-service:v9-yok": ... pull access denied,
  repository does not exist or may require authorization
```

Two things worth noticing:

- The status goes `ErrImagePull` → `ImagePullBackOff`. The second is not a
  different problem, it is the kubelet backing off between retries.
- "pull access denied" reads like an auth problem but here the tag simply does not
  exist. Docker Hub cannot distinguish "no such tag" from "no permission to see
  it", so a typo in a tag looks like a credentials failure. On kind the real
  question is usually "did I run `kind load docker-image`?".

**The app never went down.** `maxUnavailable: 0` in the rollout strategy meant the
old pods kept serving while the new one failed to start — `curl /api/products`
still answered 401 throughout.

---

## 2. Pending — unschedulable

**Produced with:** a CPU request of 50 cores.

```
kubectl -n inventory patch deploy inventory-product-service --type=json \
  -p='[{"op":"replace","path":"/spec/template/spec/containers/0/resources/requests/cpu","value":"50"}]'
```

**Found with** `describe`, in Events:

```
Warning  FailedScheduling  default-scheduler
  0/3 nodes are available: 1 node(s) had untolerated taint(s), 2 Insufficient cpu.
  preemption: 0/3 nodes are available: 3 Preemption is not helpful for scheduling.
```

That one line names both reasons: the control-plane node is tainted, and the two
workers do not have 50 cores. A Pending pod is always a scheduler message, never a
container problem — so `logs` has nothing to tell and `describe` has everything.

`Insufficient cpu` is about **requests**, not usage: the scheduler adds up the
requests already on a node, not what those pods are actually consuming.

---

## 3. OOM kill — two different failures with the same name

**Produced with:** memory limit 8Mi, then 4Mi.

**At 8Mi the pod ran fine.** Surprise: the Go services use ~2Mi at rest
(distroless image, small static binary), so 8Mi was survivable while idle. A limit
that looks absurd can still pass a smoke test and then fail under traffic — which
is exactly how memory limits get shipped wrong.

**At 4Mi:**

```
Last State:  Terminated
  Reason:    StartError
  Message:   failed to create containerd task: ... container init was
             OOM-killed (memory limit too low?)
  Exit Code: 128
```

This is *not* the classic runtime `OOMKilled`. The limit was too small for the
container runtime to start the process at all, so it failed during init with exit
code 128. The familiar one — `Reason: OOMKilled`, exit code 137 — happens when a
running process allocates past its limit, and reproducing that here would need
load, because at rest these services never approach the limit.

Worth keeping straight: **137 means the kernel killed a running
process; 128 with `StartError` means it never ran.**

Also learned along the way: Kubernetes rejects a memory *request* larger than the
limit outright —

```
Deployment ... is invalid: spec.template.spec.containers[0].resources.requests:
  Invalid value: "32Mi": must be less than or equal to memory limit of 8Mi
```

— so a partial patch that lowers only the limit fails validation rather than
producing a broken pod.

---

## 4. CrashLoopBackOff

**Produced with:** a `DATABASE_DSN` pointing at a host that does not resolve.

```
NAME                                         READY   STATUS             RESTARTS
inventory-product-service-556d4fd4d9-trf79   0/1     CrashLoopBackOff   4 (6s ago)
```

**Found with** `logs --previous`:

```json
{"level":"WARN","msg":"database not ready, retrying","attempt":9,
 "error":"... hostname resolving error: lookup olmayan-host ... no such host"}
```

`kubectl logs` without `--previous` showed the *current* container, which had just
started and had nothing useful yet. The answer was in the one that died.

The backoff is visible in the state message: `back-off 1m20s restarting failed
container`. It doubles — 10s, 20s, 40s, 80s, capped at 5m — which is why a
CrashLoopBackOff pod gets slower to recover the longer it stays broken, and why
a fix can appear not to work for a minute after it is applied.

Note the shape of this failure: the container starts, retries the database for
~30s, gives up, exits 1. That is *our* retry budget in
`postgres.Connect` running out. The startup probe never had a chance to matter,
because the process quit on its own.

---

## 5. Startup ordering — the failure we fixed rather than staged

The first `helm install` came up healthy, but every database-backed pod showed 1–2
restarts:

```
inventory-user-service-648fd6bcf7-xbskz   1/1  Running  2
```

`logs --previous` showed why:

```
"msg":"database not ready, retrying","attempt":9,
"error":"... lookup inventory-postgres ... no such host"
```

The pods started before the Postgres StatefulSet was ready, so DNS for the
headless Service did not resolve yet. Our connect retries (~30s) ran out, the
process exited, Kubernetes restarted it, and by the second or third attempt
Postgres was up.

It worked, but it is wrong: the restart counter is a monitoring signal, and a
slower database would have turned this into CrashLoopBackOff during a deploy.

**Fix:** an initContainer that blocks until the dependency answers.

```yaml
initContainers:
  - name: wait-for-postgres
    image: postgres:17-alpine
    command: ["sh", "-c", "until pg_isready -h inventory-postgres -U inventory; do sleep 2; done"]
```

The pod now sits in `Init:0/1` — an honest state — instead of crash-looping, and
restart counts stayed at 0 after the change.

---

## 6. Hand-patching a Helm-managed resource

Not a staged scenario — a mistake that is easy to make, and the most useful
thing in this file.

After `kubectl patch` replaced an env entry's `valueFrom` with a plain `value`,
the next `helm upgrade` failed:

```
Error: UPGRADE FAILED: cannot patch "inventory-product-service" with kind
Deployment: Deployment.apps ... is invalid:
spec.template.spec.containers[0].env[2].valueFrom: Invalid value: "":
  may not be specified when `value` is not empty
```

Helm's three-way merge tried to put `valueFrom` back, but it had no reason to
remove `value` — that field is not in the chart, so Helm does not know it should
not be there. The merged result had both, which Kubernetes rejects. Every
subsequent `helm upgrade` failed the same way, and `helm history` filled with
`failed` revisions while the old ReplicaSet kept serving traffic.

Ways out:

- Put the field back the way the chart has it, then upgrade (what was done here).
- `helm upgrade --force`, which replaces instead of patching — at the cost of
  recreating the resource, and therefore of downtime.
- `kubectl rollout undo`, if the previous ReplicaSet is still the one you want.

The lesson is the general one: **once Helm owns a resource, changing it by hand
leaves the two out of step, and the next upgrade is where you find out.** For a
quick experiment, `helm upgrade --set` keeps Helm as the single owner.

---

## 7. HPA that did nothing — for the right reason

The first HPA was put on `auth-service` with a comment claiming sign-in is
CPU-bound. Under 90 seconds of parallel login traffic it never moved:

```
inventory-auth-service   cpu: 3%/70%   2   4   2
```

**The reasoning was wrong, not the HPA.** bcrypt runs in **user-service** —
auth-service only forwards the call and signs a token, both cheap. The CPU-bound
service was the one without an autoscaler.

Moved to user-service and repeated the load:

```
t+ 15s   total CPU:    2m
t+ 30s   total CPU: 5420m
t+ 90s   total CPU: 9801m
inventory-user-service   cpu: 2349%/70%   2   6   6
```

2 → 6 replicas, spread 3 and 3 across the two workers by the anti-affinity rule.

Two things this made obvious:

- **The HPA measures usage against the CPU *request*.** 2349% means each pod used
  ~23× its 50m request. A service with no CPU request cannot be scaled on CPU at
  all — the most common reason an HPA "does nothing".
- 50m was a bad request value for this service. Under real load each pod wanted
  about a full core, so the scheduler was placing pods on the assumption they need
  a twentieth of what they actually use. Requests are a scheduling promise, and
  this one was a lie.

Scale-down did not happen immediately after the load stopped: the HPA's
`scaleDown.stabilizationWindowSeconds: 300` holds capacity for five minutes so a
brief dip does not cause flapping.
