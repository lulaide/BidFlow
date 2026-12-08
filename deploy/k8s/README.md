# Kubernetes 部署说明

本目录提供标准的 Kubernetes 清单（默认示例域名 `demo.tar.codes`，可按集群实际修改 `00-namespace-config.yaml` 与 `40-web-ingress.yaml`）。

## 部署顺序

```bash
# 1. 创建命名空间、ConfigMap 与 Secret（请先替换 Secret 中的密码）
kubectl apply -f deploy/k8s/00-namespace-config.yaml

# 2. 将 SQL 迁移脚本打包为 ConfigMap 并执行 Migration Job
kubectl -n bidflow create configmap bidflow-migrations \
  --from-file=server/migrations \
  --dry-run=client -o yaml | kubectl apply -f -
kubectl apply -f deploy/k8s/10-migrate-job.yaml
kubectl -n bidflow wait --for=condition=complete job/bidflow-migrate --timeout=60s

# 3. 部署双副本 API、Worker、前端与 Ingress
kubectl apply -f deploy/k8s/20-api.yaml
kubectl apply -f deploy/k8s/30-worker.yaml
kubectl apply -f deploy/k8s/40-web-ingress.yaml

# 4. （可选）部署实时演示机器人，让公开演示站 24 小时呈现实时竞拍与热榜波动
kubectl apply -f deploy/k8s/50-demobot-optional.yaml
```
