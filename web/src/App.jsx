import { useEffect, useMemo, useState } from 'react';
import {
  Activity,
  AlertCircle,
  BarChart3,
  Bell,
  LineChart as LineChartIcon,
  Plus,
  RefreshCw,
  Server,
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

const metricCards = [
  { name: 'go_goroutines', label: 'Goroutines', unit: '' },
  { name: 'go_memory_heap_alloc_bytes', label: 'Heap alloc', unit: 'bytes' },
  { name: 'go_gc_runs_total', label: 'GC runs', unit: '' },
  { name: 'process_uptime_seconds', label: 'Uptime', unit: 'sec' },
];

const chartMetrics = [
  'go_goroutines',
  'go_memory_heap_alloc_bytes',
  'go_memory_heap_sys_bytes',
  'process_uptime_seconds',
  'rate(http_requests_total{status="200"})',
];

const ranges = [
  { label: '1h', seconds: 3600, step: '1m' },
  { label: '6h', seconds: 21600, step: '5m' },
  { label: '24h', seconds: 86400, step: '15m' },
];

const initialRule = {
  name: '',
  metric_name: 'up',
  label_match: '{}',
  operator: '==',
  threshold: '0',
  for_seconds: '60',
  severity: 'critical',
  enabled: true,
};

function App() {
  const [tab, setTab] = useState('overview');
  const [targets, setTargets] = useState([]);
  const [selectedTarget, setSelectedTarget] = useState('');
  const [latest, setLatest] = useState({});
  const [chartMetric, setChartMetric] = useState(chartMetrics[0]);
  const [range, setRange] = useState(ranges[0]);
  const [series, setSeries] = useState([]);
  const [activeAlerts, setActiveAlerts] = useState([]);
  const [alertRules, setAlertRules] = useState([]);
  const [newRule, setNewRule] = useState(initialRule);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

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
    refreshLatest(selectedTarget);
    refreshChart(selectedTarget, chartMetric, range);
  }, [selectedTarget, chartMetric, range]);

  useEffect(() => {
    if (tab !== 'alerts') return;
    refreshAlerts();
    const id = window.setInterval(refreshAlerts, 10000);
    return () => window.clearInterval(id);
  }, [tab]);

  const activeTarget = useMemo(
    () => targets.find((target) => target.name === selectedTarget),
    [selectedTarget, targets],
  );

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
          const data = await fetchJSON(
            `/api/metrics/latest?name=${encodeURIComponent(metric.name)}&instance=${encodeURIComponent(targetName)}`,
          );
          next[metric.name] = data;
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
    let labels;
    try {
      labels = JSON.parse(newRule.label_match || '{}');
    } catch {
      setError('label_match must be JSON');
      return;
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
    return first.points.map((point) => ({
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
        </div>
      </header>

      <nav className="tabs" aria-label="Dashboard sections">
        <TabButton active={tab === 'overview'} icon={<Activity size={16} />} onClick={() => setTab('overview')}>
          Обзор
        </TabButton>
        <TabButton active={tab === 'targets'} icon={<Server size={16} />} onClick={() => setTab('targets')}>
          Цели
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
            <span>{activeTarget?.url ?? 'Нет целей'}</span>
          </div>
          <div className="metricGrid">
            {metricCards.map((metric) => (
              <MetricCard key={metric.name} metric={metric} value={latest[metric.name]} />
            ))}
          </div>
        </section>
      )}

      {tab === 'targets' && (
        <section className="tablePanel">
          <table>
            <thead>
              <tr>
                <th>Target</th>
                <th>Status</th>
                <th>URL</th>
                <th>Last scrape</th>
              </tr>
            </thead>
            <tbody>
              {targets.map((target) => (
                <tr key={target.name}>
                  <td>{target.name}</td>
                  <td>
                    <StatusPill target={target} />
                  </td>
                  <td>{target.url}</td>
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
          <div className="splitGrid">
            <div className="tablePanel">
              <table>
                <thead>
                  <tr>
                    <th>Rule</th>
                    <th>Severity</th>
                    <th>Metric</th>
                    <th>Value</th>
                    <th>Fired</th>
                  </tr>
                </thead>
                <tbody>
                  {activeAlerts.map((alert) => (
                    <tr key={alert.id}>
                      <td>{alert.rule_name}</td>
                      <td>
                        <span className={`severity ${alert.severity}`}>{alert.severity}</span>
                      </td>
                      <td>{alert.metric_name}</td>
                      <td>{formatValue(alert.value_at_fire, '')}</td>
                      <td>{new Date(alert.fired_at).toLocaleString()}</td>
                    </tr>
                  ))}
                  {activeAlerts.length === 0 && (
                    <tr>
                      <td colSpan="5">No active alerts</td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>

            <form className="ruleForm" onSubmit={createRule}>
              <label>
                Name
                <input
                  value={newRule.name}
                  onChange={(event) => setNewRule({ ...newRule, name: event.target.value })}
                  placeholder="Service unavailable"
                  required
                />
              </label>
              <label>
                Metric
                <input
                  value={newRule.metric_name}
                  onChange={(event) => setNewRule({ ...newRule, metric_name: event.target.value })}
                  required
                />
              </label>
              <label>
                Labels
                <input
                  value={newRule.label_match}
                  onChange={(event) => setNewRule({ ...newRule, label_match: event.target.value })}
                />
              </label>
              <div className="ruleRow">
                <label>
                  Op
                  <select value={newRule.operator} onChange={(event) => setNewRule({ ...newRule, operator: event.target.value })}>
                    {['==', '>', '<', '>=', '<='].map((op) => (
                      <option key={op} value={op}>
                        {op}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  Threshold
                  <input
                    type="number"
                    step="any"
                    value={newRule.threshold}
                    onChange={(event) => setNewRule({ ...newRule, threshold: event.target.value })}
                  />
                </label>
              </div>
              <div className="ruleRow">
                <label>
                  For, sec
                  <input
                    type="number"
                    min="0"
                    value={newRule.for_seconds}
                    onChange={(event) => setNewRule({ ...newRule, for_seconds: event.target.value })}
                  />
                </label>
                <label>
                  Severity
                  <select value={newRule.severity} onChange={(event) => setNewRule({ ...newRule, severity: event.target.value })}>
                    <option value="critical">critical</option>
                    <option value="warning">warning</option>
                    <option value="info">info</option>
                  </select>
                </label>
              </div>
              <label className="checkLine">
                <input
                  type="checkbox"
                  checked={newRule.enabled}
                  onChange={(event) => setNewRule({ ...newRule, enabled: event.target.checked })}
                />
                Enabled
              </label>
              <button className="textButton" type="submit">
                <Plus size={16} aria-hidden="true" />
                Create
              </button>
            </form>
          </div>

          <div className="tablePanel">
            <table>
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Metric</th>
                  <th>Labels</th>
                  <th>Condition</th>
                  <th>For</th>
                  <th>Enabled</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {alertRules.map((rule) => (
                  <tr key={rule.id}>
                    <td>{rule.name}</td>
                    <td>{rule.metric_name}</td>
                    <td>{JSON.stringify(rule.label_match)}</td>
                    <td>
                      {rule.operator} {rule.threshold}
                    </td>
                    <td>{rule.for_seconds}s</td>
                    <td>{rule.enabled ? 'yes' : 'no'}</td>
                    <td>
                      <button className="iconButton danger" type="button" onClick={() => deleteRule(rule.id)} aria-label={`Delete ${rule.name}`}>
                        <Trash2 size={16} aria-hidden="true" />
                      </button>
                    </td>
                  </tr>
                ))}
                {alertRules.length === 0 && (
                  <tr>
                    <td colSpan="7">No rules</td>
                  </tr>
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
