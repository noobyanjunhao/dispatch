CLUSTER ?= dispatch
NS      ?= dispatch
IMAGES  := dispatch/orbit-api:dev dispatch/netsim:dev

.PHONY: test images kind-up kind-load deploy load-tle smoke bench status logs undeploy kind-down up

## Run both services' test suites.
test:
	cd services/orbit-api && mvn -B -q verify
	cd services/netsim && go vet ./... && go test -race ./...

## Build the container images.
images:
	docker build -t dispatch/orbit-api:dev services/orbit-api
	docker build -t dispatch/netsim:dev services/netsim

## Create a local kind cluster.
kind-up:
	kind get clusters | grep -qx $(CLUSTER) || kind create cluster --config deploy/kind/cluster.yaml

## Copy the locally built images into the kind node (no registry needed).
kind-load:
	kind load docker-image --name $(CLUSTER) $(IMAGES)

## Apply all manifests and wait for the rollouts.
deploy:
	kubectl apply -k deploy/k8s
	kubectl -n $(NS) rollout status statefulset/postgres --timeout=180s
	kubectl -n $(NS) rollout status deploy/redis --timeout=120s
	kubectl -n $(NS) rollout status deploy/orbit-api --timeout=300s
	kubectl -n $(NS) rollout status deploy/netsim --timeout=120s

## Load public TLEs from CelesTrak (GROUP=active by default) through a port-forward.
load-tle:
	scripts/load-tle.sh $(or $(GROUP),active)

## End-to-end checks against the cluster.
smoke:
	scripts/smoke.sh

## Nearby-query latency: scan vs index vs cache.
bench:
	@kubectl -n $(NS) port-forward svc/orbit-api 18080:8080 >/dev/null 2>&1 & pf=$$!; sleep 3; \
	python3 scripts/bench_nearby.py http://localhost:18080; kill $$pf

status:
	kubectl -n $(NS) get pods,svc,pvc

logs:
	kubectl -n $(NS) logs -l app=orbit-api --tail=50 --prefix -c orbit-api
	kubectl -n $(NS) logs -l app=netsim --tail=20

undeploy:
	kubectl delete -k deploy/k8s --ignore-not-found

kind-down:
	kind delete cluster --name $(CLUSTER)

## Everything, from nothing to a loaded, smoke-tested cluster.
up: images kind-up kind-load deploy load-tle smoke
