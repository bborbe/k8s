---
status: completed
summary: StatefulSet and Deployment deployers now preserve a live spec.replicas of 0 when the desired count is non-zero, with the Deployment update carrying the live ResourceVersion; tests and CHANGELOG added.
execution_id: k8s-replica-scale-down-exec-008-preserve-scale-to-zero-replicas
dark-factory-version: v0.198.17
created: "2026-12-01T13:00:00Z"
queued: "2026-12-01T13:07:33Z"
started: "2026-12-01T13:13:19Z"
completed: "2026-12-01T13:15:39Z"
---

# Preserve an operator scale-to-zero in both deployers

<summary>
- The StatefulSet and Deployment deployers no longer revert an operator's `spec.replicas: 0` back to the desired count.
- When the live child is at `0` and the controller's desired count is non-zero, the live `0` is kept; the rest of the update still applies.
- Every controller that writes `spec.replicas` gets the behaviour on upgrade — no per-workload annotation and no new flag.
- Creating a child that does not exist yet is unchanged: it is created at the desired count.
- A live non-zero count is still reconciled to the desired count, so ordinary replica management is unchanged.
- The change is confined to the two shared deployers; controller code and builders are untouched.
- The Deployment deployer's update now carries the live object's `ResourceVersion`, matching the Service and ConfigMap deployers, so the API server accepts the update.
- Accepted trade-off documented: a controller can no longer raise a child from `0` to a non-zero desired count; an operator must scale it back or recreate it.
- Consumers are told through a new `## Unreleased` CHANGELOG entry.
</summary>

<objective>
Make an operator's scale-to-zero survive the controllers' next reconcile. Both the StatefulSet deployer and the Deployment deployer must preserve a live `spec.replicas: 0` when the desired count is non-zero, so the dev keep-list scale-down and staging off-hours scaling are not silently reverted.
</objective>

<context>
Read these files before making changes:

- `k8s_statefulset-deployer.go` — `(*statefulSetDeployer).Deploy`. The unconditional line `existing.Spec.Replicas = statefulSet.Spec.Replicas` in the update path is the StatefulSet clobber point.
- `k8s_deployment-deployer.go` — `(*deploymentDeployer).Deploy`. It `Get`s the live object but discards it, then `Update`s the desired object; that whole-object update is the Deployment clobber point.
- `k8s_statefulset-deployer_test.go` and `k8s_deployment-deployer_test.go` — the Ginkgo v2 + Gomega suites. Follow their structure exactly: shared object in the outer `BeforeEach`, per-case `Context` blocks stubbing the counterfeiter fakes, a `JustBeforeEach` calling `Deploy`.
- `CHANGELOG.md` — there is currently **no** `## Unreleased` heading; the topmost is `## v1.16.2`. Add `## Unreleased` at the top with the bullet.
- `docs/dod.md` — project Definition of Done.

Relevant guides (read inside the container):

- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — Ginkgo/Gomega + counterfeiter conventions.
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md` — CHANGELOG entry format.

Current StatefulSet update path (verbatim):

```go
	existing.Spec.Replicas = statefulSet.Spec.Replicas
```

Current Deployment update path (verbatim):

```go
	_, err = s.clientset.AppsV1().
		Deployments(deployment.Namespace).
		Update(ctx, &deployment, metav1.UpdateOptions{})
```
</context>

<requirements>

## 1. StatefulSet deployer — preserve a live 0

In `(*statefulSetDeployer).Deploy`, replace the unconditional assignment with a guard:

```go
if existing.Spec.Replicas == nil || *existing.Spec.Replicas != 0 ||
	statefulSet.Spec.Replicas == nil || *statefulSet.Spec.Replicas == 0 {
	existing.Spec.Replicas = statefulSet.Spec.Replicas
}
```

The rule: keep the live replicas only when the live count is a non-nil `0` AND the desired count is a non-nil value greater than `0`. In every other case the desired count wins, so a live `5` still becomes the desired `3`, and a live `0` with a desired `0` stays `0`.

## 2. Deployment deployer — preserve a live 0

In `(*deploymentDeployer).Deploy`, capture the live object instead of discarding it:

```go
existing, err := s.clientset.AppsV1().
	Deployments(deployment.Namespace).
	Get(ctx, deployment.Name, metav1.GetOptions{})
```

After the not-found branch (which still creates), and before the `Update`, add the same rule on the desired object:

```go
if existing.Spec.Replicas != nil && *existing.Spec.Replicas == 0 &&
	deployment.Spec.Replicas != nil && *deployment.Spec.Replicas > 0 {
	deployment.Spec.Replicas = existing.Spec.Replicas
}
// Match mergeService/mergeConfigMap: an Update must carry the live ResourceVersion.
deployment.ResourceVersion = existing.ResourceVersion
```

The rest of the desired object is still sent, so image, template and env updates continue to apply to a child held at `0`. The `ResourceVersion` assignment is load-bearing: the desired object is built by `NewDeploymentBuilder()` and has an empty `ResourceVersion`, so without this line the `Update` is not a valid conditional update and the Deployment-side preservation would never take effect.

## 3. Tests

Add Ginkgo contexts to both suites. Each must stub `Get` with the live object and `UpdateReturns`, then assert the replicas on the object passed to `Update`.

`k8s_statefulset-deployer_test.go`:
- live `0`, desired `3` → `Update` receives replicas `0`.
- live `0`, desired `0` → `Update` receives replicas `0`.
- live `5`, desired `3` → `Update` receives replicas `3` (the existing "different replica count" context already covers this; keep it passing).

`k8s_deployment-deployer_test.go`:
- live `0`, desired `1` → `Update` receives replicas `0`.
- live `0`, desired `0` → `Update` receives replicas `0`.
- live `5`, desired `1` → `Update` receives replicas `1`.
- the live object's `ResourceVersion` (`"123"`) is carried onto the object passed to `Update`.

Also assert `GetCallCount() == 1` and `UpdateCallCount() == 1` in the new contexts, matching the existing style.

## 4. CHANGELOG

Insert `## Unreleased` immediately above `## v1.16.2` (after the SemVer preamble):

```markdown
## Unreleased

- fix: StatefulSet and Deployment deployers preserve a live `spec.replicas: 0` when the desired count is non-zero, so an operator's scale-to-zero is not reverted on the next reconcile. Accepted trade-off: a controller can no longer raise a child from `0` to a non-zero desired count; the operator scales it back or recreates it.
- fix: the Deployment deployer's update now carries the live object's `resourceVersion`, matching the Service and ConfigMap deployers, so the API server accepts the update.
```

</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
- Keep the change confined to the two deployer files, their tests, and `CHANGELOG.md`. Do not touch builders, interfaces, or controller code.
- Follow the existing error-wrapping style (`github.com/bborbe/errors`) — no new error paths are introduced.
- Do not add a new configuration flag or annotation.
</constraints>

<verification>
Run `make precommit` from the repo root — must pass.

Before finishing, re-run the verification and walk each acceptance criterion above against the change. Confirm the existing "different replica count" contexts still pass and the new live-0 contexts assert the preserved `0`.
</verification>
