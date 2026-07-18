import { useEffect, useMemo, useState } from 'react';
import {
  Activity,
  AlertCircle,
  BarChart3,
  Bell,
  LineChart as LineChartIcon,
  Moon,
  Plus,
  RefreshCw,
  Server,
  Sun,
  Trash2,
} from 'lucide-react';
import {
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';

const appMetrics = [
  { name: 'go_goroutines', label: 'Горутины', unit: '' },
  { name: 'go_memory_heap_alloc_bytes', label: 'Память кучи', unit: 'bytes' },
  { name: 'go_memory_heap_sys_bytes', label: 'Память ОС', unit: 'bytes' },
  { name: 'go_memory_heap_inuse_bytes', label: 'Куча inuse', unit: 'bytes' },
  { name: 'go_memory_heap_objects', label: 'Объектов в куче', unit: '' },
  { name: 'go_memory_stack_inuse_bytes', label: 'Память стека', unit: 'bytes' },
  { name: 'go_gc_runs_total', label: 'Сборок мусора', unit: '' },
  { name: 'go_gc_pause_seconds_total', label: 'Паузы GC', unit: 'sec' },
  { name: 'http_requests_total', label: 'HTTP успешно', unit: '', extraLabels: { path: '/api/orders', status: '200' } },
  { name: 'http_requests_total', label: 'HTTP ошибок', unit: '', extraLabels: { path: '/api/orders', status: '500' } },
  { name: 'process_uptime_seconds', label: 'Аптайм', unit: 'sec' },
];

const processMetrics = [
  { name: 'process_cpu_percent', label: 'CPU %', unit: '%' },
  { name: 'process_rss_bytes', label: 'RSS память', unit: 'bytes' },
  { name: 'process_vsize_bytes', label: 'VSize память', unit: 'bytes' },
  { name: 'process_threads', label: 'Потоков', unit: '' },
  { name: 'process_open_fds', label: 'Открытых FD', unit: '' },
  { name: 'process_io_read_bytes', label: 'IO чтение', unit: 'bytes' },
  { name: 'process_io_write_bytes', label: 'IO запись', unit: 'bytes' },
];

const appChartMetrics = [
  'go_goroutines',
  'go_memory_heap_alloc_bytes',
  'go_memory_heap_sys_bytes',
  'go_memory_heap_inuse_bytes',
  'go_memory_heap_objects',
  'go_memory_stack_inuse_bytes',
  'go_gc_pause_seconds_total',
  'go_gc_runs_total',
  'process_uptime_seconds',
  'rate(http_requests_total{path="/api/orders",status="200"})',
  'rate(http_requests_total{path="/api/orders",status="500"})',
];

const processChartMetrics = [
  'process_cpu_percent',
  'process_rss_bytes',
  'process_vsize_bytes',
  'process_threads',
  'process_open_fds',
  'process_io_read_bytes',
  'process_io_write_bytes',
];

const hostMetrics = [
  { name: 'host_cpu_percent', label: 'CPU хоста %', unit: '%' },
  { name: 'host_mem_total_bytes', label: 'RAM всего', unit: 'bytes' },
  { name: 'host_mem_avail_bytes', label: 'RAM дост.', unit: 'bytes' },
  { name: 'host_load1', label: 'Load 1m', unit: '' },
  { name: 'host_load5', label: 'Load 5m', unit: '' },
  { name: 'host_load15', label: 'Load 15m', unit: '' },
];

const hostChartMetrics = [
  'host_cpu_percent',
  'host_mem_total_bytes',
  'host_mem_avail_bytes',
  'host_load1',
  'host_load5',
  'host_load15',
];

const ranges = [
  { label: '1h', seconds: 3600, step: '1m' },
  { label: '6h', seconds: 21600, step: '5m' },
  { label: '24h', seconds: 86400, step: '15m' },
];

const initialRule = {
  name: '',
  metric_name: 'up',
  labels: [{ key: 'instance', value: '' }],
  operator: '==',
  threshold: '0',
  for_seconds: '60',
  severity: 'critical',
  enabled: true,
};

const allMetricNames = [
  ...appMetrics.map(m => m.name),
  ...processMetrics.map(m => m.name),
  ...hostMetrics.map(m => m.name),
  'up',
  'go_gc_pause_seconds_total',
  'http_requests_total',
];

const durationPresets = [
  { label: 'сразу (0с)', value: '0' },
  { label: '30 секунд', value: '30' },
  { label: '1 минута', value: '60' },
  { label: '5 минут', value: '300' },
  { label: '10 минут', value: '600' },
];

function App() {
  const [tab, setTab] = useState('overview');
  const [targets, setTargets] = useState([]);
  const [selectedTarget, setSelectedTarget] = useState('');
  const [latest, setLatest] = useState({});
  const [chartMetric, setChartMetric] = useState(appChartMetrics[0]);
  const [range, setRange] = useState(ranges[0]);
  const [series, setSeries] = useState([]);
  const [activeAlerts, setActiveAlerts] = useState([]);
  const [alertRules, setAlertRules] = useState([]);
  const [newRule, setNewRule] = useState(initialRule);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [showForm, setShowForm] = useState(false);
  const [dark, setDark] = useState(() => {
    const saved = localStorage.getItem('gowatch-dark');
    if (saved !== null) return saved === '1';
    return window.matchMedia('(prefers-color-scheme: dark)').matches;
  });

  const activeTarget = useMemo(
    () => targets.find((target) => target.name === selectedTarget),
    [selectedTarget, targets],
  );

  const targetType = activeTarget?.type || 'http';
  const isProcess = targetType === 'process';
  const isHost = targetType === 'host';
  const metricCards = isHost ? hostMetrics : isProcess ? processMetrics : appMetrics;
  const chartMetrics = isHost ? hostChartMetrics : isProcess ? processChartMetrics : appChartMetrics;

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark);
    localStorage.setItem('gowatch-dark', dark ? '1' : '0');
  }, [dark]);

  useEffect(() => {
    refreshTargets();
    const id = window.setInterval(refreshTargets, 10000);
    return () => window.clearInterval(id);
  }, []);

  useEffect(() => {
    if (!selectedTarget && targets.length > 0) {
      setSelectedTarget(targets[0].name);
    }
  }, [selectedTarget, targets]);

  useEffect(() => {
    if (!selectedTarget) return;
    if (!chartMetrics.includes(chartMetric)) {
      setChartMetric(chartMetrics[0]);
      return;
    }
    refreshLatest(selectedTarget);
    refreshChart(selectedTarget, chartMetric, range);
  }, [selectedTarget, chartMetric, range, chartMetrics]);

  useEffect(() => {
    if (tab !== 'alerts') return;
    let active = true;
    refreshAlerts();
    const id = window.setInterval(() => { if (active) refreshAlerts(); }, 10000);
    return () => { active = false; window.clearInterval(id); };
  }, [tab]);

  useEffect(() => {
    if (tab !== 'overview' || !selectedTarget) return;
    const id = window.setInterval(() => { refreshLatest(selectedTarget); }, 1000);
    return () => window.clearInterval(id);
  }, [tab, selectedTarget]);

  async function refreshTargets() {
    try {
      const data = await fetchJSON('/api/targets');
      setTargets(data);
      setError('');
    } catch (err) {
      setError(err.message);
    }
  }

  async function refreshLatest(targetName) {
    const next = {};
    await Promise.all(
      metricCards.map(async (metric) => {
        try {
          const labelParams = metric.extraLabels && Object.keys(metric.extraLabels).length
            ? '&' + Object.entries(metric.extraLabels).map(([k, v]) => k + '=' + encodeURIComponent(v)).join('&')
            : '';
          const data = await fetchJSON(
            `/api/metrics/latest?name=${encodeURIComponent(metric.name)}${labelParams}&instance=${encodeURIComponent(targetName)}`,
          );
          const storeKey = metric.extraLabels
            ? metric.name + '_' + Object.values(metric.extraLabels).join('_')
            : metric.name;
          next[storeKey] = data;
        } catch {
          next[metric.name] = null;
        }
      }),
    );
    setLatest(next);
  }

  async function refreshChart(targetName, metric, nextRange) {
    setLoading(true);
    try {
      const to = Math.floor(Date.now() / 1000);
      const from = to - nextRange.seconds;
      const url = metric.startsWith('rate(')
        ? `/api/metrics/range?query=${encodeURIComponent(addInstanceToRate(metric, targetName))}&from=${from}&to=${to}&step=${nextRange.step}`
        : `/api/metrics/range?name=${encodeURIComponent(metric)}&instance=${encodeURIComponent(targetName)}&from=${from}&to=${to}&step=${nextRange.step}`;
      const data = await fetchJSON(url);
      setSeries(data.series ?? []);
      setError('');
    } catch (err) {
      setSeries([]);
      setError(err.message);
    } finally {
      setLoading(false);
    }
  }

  async function refreshAlerts() {
    try {
      const [active, rules] = await Promise.all([
        fetchJSON('/api/alerts/active'),
        fetchJSON('/api/alerts/rules'),
      ]);
      setActiveAlerts(active);
      setAlertRules(rules);
      setError('');
    } catch (err) {
      setError(err.message);
    }
  }

  async function createRule(event) {
    event.preventDefault();
    const labels = {};
    for (const l of newRule.labels) {
      if (l.key.trim()) labels[l.key.trim()] = l.value.trim();
    }

    try {
      await fetchJSON('/api/alerts/rules', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name: newRule.name,
          metric_name: newRule.metric_name,
          label_match: labels,
          operator: newRule.operator,
          threshold: Number(newRule.threshold),
          for_seconds: Number(newRule.for_seconds),
          severity: newRule.severity,
          enabled: newRule.enabled,
        }),
      });
      setNewRule(initialRule);
      await refreshAlerts();
    } catch (err) {
      setError(err.message);
    }
  }

  async function deleteRule(id) {
    try {
      await fetchJSON(`/api/alerts/rules/${id}`, { method: 'DELETE' });
      await refreshAlerts();
    } catch (err) {
      setError(err.message);
    }
  }

  const chartData = useMemo(() => {
    const first = series[0];
    if (!first) return [];
    return (first.points || []).map((point) => ({
      time: formatTime(point.timestamp),
      value: point.value,
    }));
  }, [series]);

  return (
    <main className="appShell">
      <header className="topbar">
        <div className="brand">
          <Activity size={22} aria-hidden="true" />
          <span>GoWatch</span>
        </div>
        <div className="targetPicker">
          <Server size={16} aria-hidden="true" />
          <select
            aria-label="Target"
            value={selectedTarget}
            onChange={(event) => setSelectedTarget(event.target.value)}
          >
            {targets.map((target) => (
              <option key={target.name} value={target.name}>
                {target.name}
              </option>
            ))}
          </select>
          <button className="iconButton" type="button" onClick={() => selectedTarget && refreshLatest(selectedTarget)} aria-label="Refresh metrics">
            <RefreshCw size={16} aria-hidden="true" />
          </button>
          <button className="themeToggle" type="button" onClick={() => setDark(!dark)} aria-label="Toggle theme">
            {dark ? <Sun size={16} aria-hidden="true" /> : <Moon size={16} aria-hidden="true" />}
          </button>
        </div>
      </header>

      <nav className="tabs" aria-label="Dashboard sections">
        <TabButton active={tab === 'overview'} icon={<Activity size={16} />} onClick={() => setTab('overview')}>
          Обзор
        </TabButton>
        <TabButton active={tab === 'targets'} icon={<Server size={16} />} onClick={() => setTab('targets')}>
          Сервисы
        </TabButton>
        <TabButton active={tab === 'charts'} icon={<LineChartIcon size={16} />} onClick={() => setTab('charts')}>
          Графики
        </TabButton>
        <TabButton active={tab === 'alerts'} icon={<Bell size={16} />} onClick={() => setTab('alerts')}>
          Алерты
        </TabButton>
      </nav>

      {error && (
        <div className="errorBanner" role="alert">
          <AlertCircle size={16} aria-hidden="true" />
          {error}
        </div>
      )}

      {tab === 'overview' && (
        <section className="sectionStack">
          <div className="statusStrip">
            <StatusPill target={activeTarget} />
            <span>{activeTarget?.url || (activeTarget ? `process target (${activeTarget.name})` : null) || 'Нет целей'}</span>
          </div>
          <div className="metricGrid">
            {metricCards.map((metric) => (
              <MetricCard key={metric.name + '_' + (metric.extraLabels?.status || '')} metric={metric} value={latest[metric.name + '_' + (metric.extraLabels ? Object.values(metric.extraLabels).join('_') : '')] ?? latest[metric.name]} />
            ))}
          </div>
        </section>
      )}

      {tab === 'targets' && (
        <section className="tablePanel">
          <table>
            <thead>
                <tr>
                  <th>Сервис</th>
                  <th>Статус</th>
                  <th>URL / тип</th>
                  <th>Последний скрап</th>
                </tr>
              </thead>
              <tbody>
                {targets.map((target) => (
                  <tr key={target.name}>
                    <td>{target.name}</td>
                    <td>
                      <StatusPill target={target} />
                    </td>
                    <td>{target.url || 'process'}</td>
                    <td>{target.last_scrape ? new Date(target.last_scrape).toLocaleString() : 'no data'}</td>
                  </tr>
                ))}
            </tbody>
          </table>
        </section>
      )}

      {tab === 'charts' && (
        <section className="chartSection">
          <div className="chartControls">
            <label>
              Metric
              <select value={chartMetric} onChange={(event) => setChartMetric(event.target.value)}>
                {chartMetrics.map((metric) => (
                  <option key={metric} value={metric}>
                    {metric}
                  </option>
                ))}
              </select>
            </label>
            <div className="segmented" role="group" aria-label="Range">
              {ranges.map((item) => (
                <button
                  key={item.label}
                  type="button"
                  className={range.label === item.label ? 'active' : ''}
                  onClick={() => setRange(item)}
                >
                  {item.label}
                </button>
              ))}
            </div>
            <button className="textButton" type="button" onClick={() => selectedTarget && refreshChart(selectedTarget, chartMetric, range)}>
              <BarChart3 size={16} aria-hidden="true" />
              Refresh
            </button>
          </div>
          <div className="chartCanvas" aria-busy={loading}>
            {chartData.length > 0 ? (
              <ResponsiveContainer width="100%" height="100%">
                <LineChart data={chartData} margin={{ top: 12, right: 16, bottom: 8, left: 0 }}>
                  <CartesianGrid stroke="#dde3ea" strokeDasharray="3 3" />
                  <XAxis dataKey="time" minTickGap={28} tick={{ fontSize: 12 }} />
                  <YAxis tick={{ fontSize: 12 }} width={72} />
                  <Tooltip />
                  <Line type="monotone" dataKey="value" stroke="#256f8f" strokeWidth={2} dot={false} isAnimationActive={false} />
                </LineChart>
              </ResponsiveContainer>
            ) : (
              <div className="emptyState">{loading ? 'Loading' : 'No data'}</div>
            )}
          </div>
        </section>
      )}

      {tab === 'alerts' && (
        <section className="alertsSection">
          <h3 className="sectionTitle">Активные алерты</h3>
          <div className="tablePanel">
            <table>
              <thead>
                <tr>
                  <th>Правило</th>
                  <th>Уровень</th>
                  <th>Метрика</th>
                  <th>Значение</th>
                  <th>Сработал</th>
                </tr>
              </thead>
              <tbody>
                {activeAlerts.map((alert) => (
                  <tr key={alert.id}>
                    <td>{alert.rule_name}</td>
                    <td><span className={`severity ${alert.severity}`}>{alert.severity}</span></td>
                    <td>{alert.metric_name}</td>
                    <td>{formatValue(alert.value_at_fire, '')}</td>
                    <td>{new Date(alert.fired_at).toLocaleString()}</td>
                  </tr>
                ))}
                {activeAlerts.length === 0 && (
                  <tr><td colSpan="5" className="emptyCell">Нет активных алертов</td></tr>
                )}
              </tbody>
            </table>
          </div>

          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 8 }}>
            <h3 className="sectionTitle">Правила</h3>
            <button className="textButton" type="button" onClick={() => { if (showForm) { setNewRule(initialRule); } else { setNewRule({ ...initialRule, labels: [{ key: 'instance', value: activeTarget?.name || '' }] }); } setShowForm(!showForm); }}>
              <Plus size={16} aria-hidden="true" />
              {showForm ? 'Отмена' : 'Добавить правило'}
            </button>
          </div>

          {showForm && (
            <form className="ruleForm" onSubmit={createRule} style={{ marginBottom: 14 }}>
              <label>Название правила
                <input value={newRule.name} onChange={(e) => setNewRule({ ...newRule, name: e.target.value })} placeholder="например: Высокая нагрузка CPU" required />
              </label>
              <label>Метрика
                <select value={newRule.metric_name} onChange={(e) => setNewRule({ ...newRule, metric_name: e.target.value })}>
                  {allMetricNames.map((m) => (<option key={m} value={m}>{m}</option>))}
                </select>
              </label>
              <label>Лейблы
                {newRule.labels.map((l, i) => (
                  <div key={i} style={{ display: 'flex', gap: 6, marginTop: i > 0 ? 4 : 0 }}>
                    <input
                      placeholder="ключ"
                      value={l.key}
                      onChange={(e) => {
                        const next = [...newRule.labels];
                        next[i] = { ...next[i], key: e.target.value };
                        setNewRule({ ...newRule, labels: next });
                      }}
                      style={{ flex: 1, minWidth: 0 }}
                    />
                    <span style={{ alignSelf: 'center', color: 'var(--text-secondary)' }}>=</span>
                    <input
                      placeholder="значение"
                      value={l.value}
                      onChange={(e) => {
                        const next = [...newRule.labels];
                        next[i] = { ...next[i], value: e.target.value };
                        setNewRule({ ...newRule, labels: next });
                      }}
                      style={{ flex: 1, minWidth: 0 }}
                    />
                    <button type="button" className="iconButton danger" onClick={() => {
                      if (newRule.labels.length <= 1) return;
                      setNewRule({ ...newRule, labels: newRule.labels.filter((_, j) => j !== i) });
                    }} style={{ flexShrink: 0, width: 30, height: 30, padding: 0, fontSize: 14 }}>×</button>
                  </div>
                ))}
                <button type="button" className="textButton" style={{ marginTop: 6, fontSize: 12 }} onClick={() => {
                  setNewRule({ ...newRule, labels: [...newRule.labels, { key: '', value: '' }] });
                }}>+ добавить лейбл</button>
              </label>
              <div className="ruleRow">
                <label>Оператор
                  <select value={newRule.operator} onChange={(e) => setNewRule({ ...newRule, operator: e.target.value })}>
                    <option value=">">&gt; больше</option>
                    <option value=">=">&gt;= больше или равно</option>
                    <option value="<">&lt; меньше</option>
                    <option value="<=">&lt;= меньше или равно</option>
                    <option value="==">== равно</option>
                  </select>
                </label>
                <label>Пороговое значение
                  <input type="number" step="any" value={newRule.threshold} onChange={(e) => setNewRule({ ...newRule, threshold: e.target.value })} placeholder="0" />
                </label>
              </div>
              <div className="ruleRow">
                <label>Длительность нарушения
                  <select value={newRule.for_seconds} onChange={(e) => setNewRule({ ...newRule, for_seconds: e.target.value })}>
                    {durationPresets.map((d) => (<option key={d.value} value={d.value}>{d.label}</option>))}
                  </select>
                </label>
                <label>Уровень критичности
                  <select value={newRule.severity} onChange={(e) => setNewRule({ ...newRule, severity: e.target.value })}>
                    <option value="critical">critical</option>
                    <option value="warning">warning</option>
                    <option value="info">info</option>
                  </select>
                </label>
              </div>
              <label className="checkLine">
                <input type="checkbox" checked={newRule.enabled} onChange={(e) => setNewRule({ ...newRule, enabled: e.target.checked })} />
                Включить правило сразу
              </label>
              <button className="textButton" type="submit"><Plus size={16} /> Создать правило</button>
            </form>
          )}

          <div className="tablePanel">
            <table>
              <thead>
                <tr>
                  <th>Название</th>
                  <th>Метрика</th>
                  <th>Условие</th>
                  <th>Длит.</th>
                  <th>Уровень</th>
                  <th>Вкл.</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {alertRules.map((rule) => (
                  <tr key={rule.id}>
                    <td>{rule.name}</td>
                    <td>{rule.metric_name}</td>
                    <td>{rule.operator} {rule.threshold}</td>
                    <td>{rule.for_seconds}с</td>
                    <td><span className={`severity ${rule.severity}`}>{rule.severity}</span></td>
                    <td>{rule.enabled ? 'да' : 'нет'}</td>
                    <td>
                      <button className="iconButton danger" type="button" onClick={() => deleteRule(rule.id)} aria-label="Удалить">
                        <Trash2 size={16} aria-hidden="true" />
                      </button>
                    </td>
                  </tr>
                ))}
                {alertRules.length === 0 && (
                  <tr><td colSpan="7" className="emptyCell">Нет правил</td></tr>
                )}
              </tbody>
            </table>
          </div>
        </section>
      )}
    </main>
  );
}

function TabButton({ active, icon, children, onClick }) {
  return (
    <button type="button" className={active ? 'active' : ''} onClick={onClick}>
      {icon}
      {children}
    </button>
  );
}

function MetricCard({ metric, value }) {
  return (
    <article className="metricCard">
      <span>{metric.label}</span>
      <strong>{value ? formatValue(value.value, metric.unit) : 'no data'}</strong>
      <small>{metric.name}</small>
    </article>
  );
}

function StatusPill({ target }) {
  const up = Boolean(target?.up);
  return <span className={up ? 'status up' : 'status down'}>{up ? 'up' : 'down'}</span>;
}

async function fetchJSON(url, options) {
  const response = await fetch(url, options);
  if (!response.ok) {
    const body = await response.json().catch(() => ({}));
    throw new Error(body.error ?? `HTTP ${response.status}`);
  }
  if (response.status === 204) return null;
  return response.json();
}

function addInstanceToRate(metric, targetName) {
  return metric.replace('})', `,instance="${targetName}"})`);
}

function formatTime(value) {
  return new Date(value).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

function formatValue(value, unit) {
  if (unit === 'bytes') {
    if (value > 1024 * 1024) return `${(value / 1024 / 1024).toFixed(1)} MiB`;
    if (value > 1024) return `${(value / 1024).toFixed(1)} KiB`;
  }
  if (Math.abs(value) >= 1000) return value.toFixed(0);
  if (Math.abs(value) >= 10) return value.toFixed(1);
  return value.toFixed(3).replace(/\.?0+$/, '');
}

export default App;
