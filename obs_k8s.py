#!/usr/bin/env python3
"""Menambahkan objek observabilitas (Tugas 8) ke berkas k8s/ yang SUDAH ADA, pada bagian milik anggota.
Pemakaian (dari root repositori):   OWNER=<1|2|3|4> python3 obs_k8s.py      (aman dijalankan ulang)"""
import json, os, re, sys

NS = 'supermart-k8s'
OWNER = int(os.environ.get('OWNER', '0'))
if OWNER not in (1, 2, 3, 4):
    sys.exit('Isi OWNER=1|2|3|4, contoh: OWNER=4 python3 obs_k8s.py')

def meta(kind, name, app, tier='observability'):
    return f'kind: {kind}\nmetadata:\n  name: {name}\n  namespace: {NS}\n  labels:\n    app: {app}\n    part-of: supermart\n    tier: {tier}\n'
def ind(s, n):
    return '\n'.join((' ' * n + l) if l.strip() else '' for l in s.rstrip('\n').split('\n'))

def headless(name, app):
    return 'apiVersion: v1\n' + meta('Service', name, app, 'service') + f'''spec:
  clusterIP: None          # headless + privat: dipakai Prometheus (DNS SD) untuk men-scrape tiap Pod
  selector:
    app: {app}
  ports:
    - name: metrics
      port: 9100
      targetPort: 9100
'''

PROM_YML = '''global:
  scrape_interval: 15s
scrape_configs:
  - job_name: order-service
    dns_sd_configs:
      - names: ["order-metrics.supermart-k8s.svc.cluster.local"]
        type: A
        port: 9100
  - job_name: catalog-service
    dns_sd_configs:
      - names: ["catalog-metrics.supermart-k8s.svc.cluster.local"]
        type: A
        port: 9100
  - job_name: inventory-service
    dns_sd_configs:
      - names: ["inventory-metrics.supermart-k8s.svc.cluster.local"]
        type: A
        port: 9100
'''

def dashboard():
    ds = {'type': 'prometheus', 'uid': 'prometheus'}
    def panel(i, title, x, y, targets, unit):
        return {'id': i, 'type': 'timeseries', 'title': title, 'datasource': ds,
                'gridPos': {'h': 8, 'w': 12, 'x': x, 'y': y},
                'fieldConfig': {'defaults': {'unit': unit}, 'overrides': []}, 'options': {},
                'targets': [{'refId': chr(65 + k), 'expr': e, 'legendFormat': l, 'datasource': ds} for k, (e, l) in enumerate(targets)]}
    panels = [
        panel(1, 'Rate (RPS) per layanan', 0, 0,
              [('sum by (service) (rate(http_requests_total[5m]))', '{{service}}')], 'reqps'),
        panel(2, 'Error Rate (%)', 12, 0,
              [('(sum(rate(http_requests_total{status=~"5.."}[5m])) or vector(0)) / sum(rate(http_requests_total[5m])) * 100', 'HTTP 5xx (%)'),
               ('(sum(rate(http_requests_total{status=~"4.."}[5m])) or vector(0)) / sum(rate(http_requests_total[5m])) * 100', 'HTTP 4xx (%)')], 'percent'),
        panel(3, 'Duration: latensi p95 / p99 / rata-rata', 0, 8,
              [('histogram_quantile(0.95, sum by (le) (rate(http_request_duration_seconds_bucket[5m])))', 'p95'),
               ('histogram_quantile(0.99, sum by (le) (rate(http_request_duration_seconds_bucket[5m])))', 'p99'),
               ('sum(rate(http_request_duration_seconds_sum[5m])) / sum(rate(http_request_duration_seconds_count[5m]))', 'rata-rata')], 's'),
        panel(4, 'Rate gRPC (catalog-service)', 12, 8,
              [('sum by (method, code) (rate(grpc_requests_total[5m]))', '{{method}} {{code}}')], 'reqps'),
    ]
    return {'uid': 'supermart-obs', 'title': 'Nusantara SuperMart — Observability', 'schemaVersion': 39, 'version': 1,
            'refresh': '10s', 'time': {'from': 'now-30m', 'to': 'now'}, 'tags': ['supermart', 'red'], 'panels': panels}

def cm_prometheus():
    return 'apiVersion: v1\n' + meta('ConfigMap', 'prometheus-config', 'prometheus') + 'data:\n  prometheus.yml: |\n' + ind(PROM_YML, 4) + '\n'

def cm_grafana():
    datasource = '''apiVersion: 1
datasources:
  - name: Prometheus
    uid: prometheus
    type: prometheus
    access: proxy
    url: http://prometheus-svc:9090
    isDefault: true
'''
    provider = '''apiVersion: 1
providers:
  - name: supermart
    orgId: 1
    folder: ''
    type: file
    options:
      path: /etc/grafana/dashboards
'''
    dj = json.dumps(dashboard(), ensure_ascii=False, separators=(',', ':'))
    return ('apiVersion: v1\n' + meta('ConfigMap', 'grafana-config', 'grafana') + 'data:\n  datasource.yml: |\n' + ind(datasource, 4) +
            '\n  dashboard-provider.yml: |\n' + ind(provider, 4) + '\n  supermart-dashboard.json: |\n' + ind(dj, 4) + '\n')

def secret_grafana():
    return 'apiVersion: v1\n' + meta('Secret', 'grafana-secret', 'grafana') + 'type: Opaque\nstringData:\n  GF_SECURITY_ADMIN_USER: "admin"\n  GF_SECURITY_ADMIN_PASSWORD: "admin123"\n'

def dep_simple(name, image, port_lines, extra_env='', args='', probe_path='/', probe_port=0, volumes='', mounts='', mem='256Mi'):
    return f'''apiVersion: apps/v1
{meta('Deployment', name, name)}spec:
  replicas: 1
  selector:
    matchLabels:
      app: {name}
  template:
    metadata:
      labels:
        app: {name}
        part-of: supermart
        tier: observability
    spec:
      containers:
        - name: {name}
          image: {image}
          imagePullPolicy: IfNotPresent
{args}          ports:
{port_lines}{extra_env}          readinessProbe:
            httpGet:
              path: {probe_path}
              port: {probe_port}
            initialDelaySeconds: 5
            periodSeconds: 5
            failureThreshold: 12
          resources:
            requests:
              cpu: 50m
              memory: 64Mi
            limits:
              memory: {mem}
{mounts}{volumes}'''

def dep_jaeger():
    return dep_simple('jaeger', 'jaegertracing/all-in-one:1.57',
        '            - containerPort: 16686\n              name: ui\n            - containerPort: 4317\n              name: otlp-grpc\n            - containerPort: 4318\n              name: otlp-http\n',
        extra_env='          env:\n            - name: COLLECTOR_OTLP_ENABLED\n              value: "true"\n            - name: MEMORY_MAX_TRACES\n              value: "5000"\n',
        probe_path='/', probe_port=16686, mem='512Mi')

def dep_prometheus():
    return dep_simple('prometheus', 'prom/prometheus:v2.53.0',
        '            - containerPort: 9090\n              name: http\n',
        args='          args:\n            - --config.file=/etc/prometheus/prometheus.yml\n            - --storage.tsdb.path=/prometheus\n            - --storage.tsdb.retention.time=2h\n',
        probe_path='/-/ready', probe_port=9090, mem='512Mi',
        mounts='          volumeMounts:\n            - name: config\n              mountPath: /etc/prometheus/prometheus.yml\n              subPath: prometheus.yml\n              readOnly: true\n            - name: data\n              mountPath: /prometheus\n',
        volumes='      volumes:\n        - name: config\n          configMap:\n            name: prometheus-config\n        - name: data\n          emptyDir: {}\n')

def dep_grafana():
    return dep_simple('grafana', 'grafana/grafana:10.4.2',
        '            - containerPort: 3000\n              name: http\n',
        extra_env='''          envFrom:
            - secretRef:
                name: grafana-secret
          env:
            - name: GF_USERS_ALLOW_SIGN_UP
              value: "false"
''',
        probe_path='/api/health', probe_port=3000, mem='384Mi',
        mounts='''          volumeMounts:
            - name: config
              mountPath: /etc/grafana/provisioning/datasources/datasource.yml
              subPath: datasource.yml
              readOnly: true
            - name: config
              mountPath: /etc/grafana/provisioning/dashboards/provider.yml
              subPath: dashboard-provider.yml
              readOnly: true
            - name: config
              mountPath: /etc/grafana/dashboards/supermart-dashboard.json
              subPath: supermart-dashboard.json
              readOnly: true
''',
        volumes='      volumes:\n        - name: config\n          configMap:\n            name: grafana-config\n')

def svc(name, app, ports):
    p = ''.join(f'    - name: {a}\n      port: {b}\n      targetPort: {b}\n' for a, b in ports)
    return 'apiVersion: v1\n' + meta('Service', name, app) + f'spec:\n  type: ClusterIP\n  selector:\n    app: {app}\n  ports:\n{p}'

PLAN = {
    1: {'01-configmap.yaml': [cm_grafana], '02-secret.yaml': [secret_grafana], '04-deployment.yaml': [dep_grafana],
        '05-service.yaml': [lambda: svc('grafana-svc', 'grafana', [('http', 3000)])]},
    2: {'05-service.yaml': [lambda: headless('catalog-metrics', 'catalog-service')]},
    3: {'01-configmap.yaml': [cm_prometheus], '04-deployment.yaml': [dep_jaeger, dep_prometheus],
        '05-service.yaml': [lambda: svc('jaeger-svc', 'jaeger', [('ui', 16686), ('otlp-grpc', 4317), ('otlp-http', 4318)]),
                            lambda: svc('prometheus-svc', 'prometheus', [('http', 9090)]),
                            lambda: headless('inventory-metrics', 'inventory-service')]},
    4: {'05-service.yaml': [lambda: headless('order-metrics', 'order-service')]},
}

BAN = re.compile(r'(?m)^#={20,}\n# (?:BERSAMA|ANGGOTA (\d))[^\n]*\n#={20,}\n')
def ident(doc):
    m = re.search(r'(?m)^kind: (\w+)\nmetadata:\n  name: (\S+)', doc)
    return m.groups()

for fname, makers in PLAN[OWNER].items():
    path = os.path.join('k8s', fname)
    text = open(path, encoding='utf-8').read()
    ms = list(BAN.finditer(text))
    out = text[:ms[0].start()]
    for i, m in enumerate(ms):
        last = i + 1 == len(ms)
        body = text[m.end():(len(text) if last else ms[i + 1].start())]
        owner = int(m.group(1)) if m.group(1) else 0   # 0 = bagian BERSAMA (tidak disentuh)
        if owner == OWNER:
            docs = [d.strip('\n') for d in re.split(r'(?m)^---\s*$', body) if d.strip()]
            existing = {ident(d) for d in docs if ident(d)}
            added = 0
            for mk in makers:
                d = mk().strip('\n')
                if ident(d) in existing:
                    print(f'{fname}: {ident(d)[1]} sudah ada, dilewati'); continue
                docs.append(d); added += 1; print(f'{fname}: + {ident(d)[0]}/{ident(d)[1]}')
            body = '---\n'.join(d + '\n' for d in docs) + ('' if last else '---\n\n')
        out += m.group(0) + body
    open(path, 'w', encoding='utf-8').write(out)
print('Selesai.')
