# k8s-ai-healer

**k8s-ai-healer**, Kubernetes kümelerinde `CrashLoopBackOff` veya yüksek yeniden başlatma (`RestartCount`) döngüsüne giren podları otomatik tespit eden, konteyner loglarını ve Kubernetes olaylarını toplayarak **Gemini LLM** ile kök neden analizi (RCA) yapan ve politika bazlı otomatik iyileştirme (Self-Healing) uygulayan Kubebuilder tabanlı bir Kubernetes Operatörüdür.

## Mimari

```mermaid
flowchart LR
    HP[HealingPolicy CRD] -->|Spec: TargetNamespace, Threshold, AutoHeal| CTRL[k8s-ai-healer Controller]
    CTRL -->|Watch & List Pods| K8S[(Kubernetes API)]
    K8S -->|Logs & Events| COL[Diagnostics Collector]
    COL --> RCA{RCA Engine}
    RCA -->|GEMINI_API_KEY via Secret| LLM[Gemini API]
    RCA -->|Graceful Fallback| HEUR[Heuristic RCA]
    LLM --> CTRL
    HEUR --> CTRL
    CTRL -->|Delete Unhealthy Pod & Update Status| K8S
    CTRL -->|/metrics :8080| PROM[Prometheus]
    PROM --> GRAF[Grafana Dashboard]
```

## Temel Özellikler

* **Bildirimsel Politika Yönetimi (`HealingPolicy` CRD):** İzlenecek namespace, yeniden başlatma eşiği (`restartThreshold`), otomatik onarım anahtarı (`autoHeal`) ve LLM modeli (`llmModel`) YAML üzerinden yönetilir.
* **Kapsamlı Teşhis Toplama:** Çöken konteynerin bir önceki oturum logları (`Previous: true`), çıkış kodları (`ExitCode`) ve son Kubernetes `Event` kayıtları otomatik toplanır.
* **Yedekli Kök Neden Analizi (LLM + Heuristic Fallback):** Canlı teşhis için Gemini REST API kullanılır; API anahtarı yoksa veya dış ağ erişilemezse sistem kesintiye uğramadan kural tabanlı `Heuristic RCA` motoruna düşer.
* **Cooldown Koruması:** Aynı politika üzerinde 30 saniyelik bekleme penceresi uygulayarak API fırtınalarını (API storm) ve ardışık gereksiz müdahaleleri engeller.
* **Gözlemlenebilirlik (Observability):** Özel Prometheus metrikleri (`k8s_ai_healer_unhealthy_pods_detected_total`, `k8s_ai_healer_healing_actions_total`, `k8s_ai_healer_rca_requests_total`, `k8s_ai_healer_rca_duration_seconds`) ve otomatik yapılandırılmış Grafana panosu içerir.

## Hızlı Kurulum (Kind)

### 1. İmajı Derle ve Kümeye Yükle
```bash
make manifests
make docker-build IMG=k8s-ai-healer:v0.1.0
kind load docker-image k8s-ai-healer:v0.1.0 --name self-healing-lab
```

### 2. Namespace, Secret ve Operatörü Dağıt
```bash
kubectl create namespace k8s-ai-healer-system --dry-run=client -o yaml | kubectl apply -f -

kubectl create secret generic gemini-api-secret \
  -n k8s-ai-healer-system \
  --from-literal=GEMINI_API_KEY="YOUR_GEMINI_API_KEY" \
  --dry-run=client -o yaml | kubectl apply -f -

make deploy IMG=k8s-ai-healer:v0.1.0
```

### 3. İzleme Yığınını (Prometheus & Grafana) Kur
```bash
kubectl apply -f config/monitoring/monitoring-stack.yaml
kubectl port-forward -n monitoring svc/grafana 3000:3000
```
Tarayıcıdan `http://localhost:3000` adresine (`admin` / `admin`) erişerek canlı paneli açın.

### 4. Örnek Politika ve Kaos Testi
```bash
kubectl apply -f config/samples/ops_v1alpha1_healingpolicy.yaml
kubectl apply -f config/samples/chaos-crash-deployment.yaml
```
Teşhis ve iyileştirme çıktısını inceleyin:
```bash
kubectl get healingpolicy default-healer -o yaml
```
Test bitiminde bozuk dağıtımı temizleyin:
```bash
kubectl delete -f config/samples/chaos-crash-deployment.yaml
```

