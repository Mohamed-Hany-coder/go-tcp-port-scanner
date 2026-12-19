'use strict';

const $ = (id) => document.getElementById(id);
const PENDING = 'PENDING';
const STATUS_LABELS = { OPEN: 'Open', CLOSED: 'Closed', TIMEOUT: 'No answer', UNREACHABLE: 'Unreachable', ERROR: 'Error', PENDING: 'Not scanned' };
const LEGEND = [['OPEN', 'Open'], ['CLOSED', 'Closed'], ['TIMEOUT', 'No answer'], ['ERROR', 'Error'], [PENDING, 'Not scanned']];
const ORDER_LABELS = { ascending: 'Lowest first', random: 'Random', common: 'Common ports first' };
const PAGE_SIZE = 200;

let options; // what the server supports, from /api/options
let mode = 'scan';
let controller = null; // set while a scan or comparison runs

// ---------- helpers ----------

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

const colorGroup = (status) => (status === 'UNREACHABLE' ? 'ERROR' : status);
const title = (id) => id[0].toUpperCase() + id.slice(1);
const count = (n) => n.toLocaleString('en-US');

function duration(ms) {
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60000) return `${(ms / 1000).toFixed(ms < 10000 ? 2 : 1)} s`;
  if (ms >= 2 * 3600000) return `${Math.round(ms / 3600000)} hours`;
  const seconds = Math.round(ms / 1000);
  return seconds % 60 ? `${Math.floor(seconds / 60)} min ${seconds % 60} s` : `${seconds / 60} min`;
}

// parsePorts mirrors the server's port syntax. It returns null if invalid.
function parsePorts(spec) {
  const ports = new Set();
  for (const part of spec.split(',')) {
    const match = part.trim().match(/^(\d+)(?:\s*-\s*(\d+))?$/);
    if (!match) return null;
    const first = Number(match[1]);
    const last = match[2] === undefined ? first : Number(match[2]);
    if (first < 1 || last > 65535 || first > last) return null;
    for (let port = first; port <= last; port++) ports.add(port);
  }
  return [...ports].sort((a, b) => a - b);
}

// throttle returns a function that runs draw in an animation frame, at most once
// per interval.
function throttle(draw, interval) {
  let last = 0;
  let waiting = false;
  return () => {
    if (waiting) return;
    waiting = true;
    setTimeout(() => requestAnimationFrame(() => {
      waiting = false;
      last = performance.now();
      draw();
    }), Math.max(0, interval - (performance.now() - last)));
  };
}

// ---------- scan data ----------

class ScanState {
  constructor(request, ports) {
    this.request = request;
    this.ports = ports;
    this.results = new Map(); // by port
    this.counts = { OPEN: 0, CLOSED: 0, TIMEOUT: 0, ERROR: 0 };
    this.samples = []; // activity over time
    this.corrected = 0; // ports whose recheck changed the result
    this.peak = 0;
    this.started = performance.now();
    this.elapsed = 0; // set if the scan ends early
    this.final = null; // the server's closing message
  }

  statusAt(i) {
    const result = this.results.get(this.ports[i]);
    return result ? result.status : PENDING;
  }

  apply(message) {
    for (const result of message.results) {
      const previous = this.results.get(result.port);
      if (previous) {
        this.counts[colorGroup(previous.status)]--;
        if (previous.status !== result.status) this.corrected++;
      }
      this.counts[colorGroup(result.status)]++;
      this.results.set(result.port, result);
    }
    this.peak = Math.max(this.peak, message.active);
    this.samples.push({ t: message.elapsedMs, active: message.active, limit: message.limit });
    // Keep the chart light on long scans by dropping every second sample.
    if (this.samples.length > 800) this.samples = this.samples.filter((_, i) => i % 2 === 0);
  }

  time() {
    if (this.final) return this.final.durationMs;
    return this.elapsed || performance.now() - this.started;
  }
}

// runScan streams one scan into state. It resolves when the scan completes and
// throws an AbortError when signal stops it, which also stops the server.
async function runScan(state, signal, onUpdate) {
  state.started = performance.now();
  try {
    const response = await fetch('/api/scan', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(state.request),
      signal,
    });
    if (!response.ok) {
      const problem = await response.json().catch(() => null);
      throw new Error(problem ? problem.error : `The scanner answered with status ${response.status}.`);
    }
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    let buffer = '';
    for (;;) {
      const { value, done } = await reader.read();
      if (done) throw new TypeError('stream ended early');
      const lines = (buffer + value).split('\n');
      buffer = lines.pop();
      for (const line of lines) {
        const message = JSON.parse(line);
        if (message.type === 'error') throw new Error(message.error);
        if (message.type === 'progress') state.apply(message);
        if (message.type === 'done') {
          state.final = message;
          state.peak = message.peak;
          return;
        }
      }
      onUpdate();
    }
  } catch (error) {
    if (signal.aborted) throw new DOMException('Stopped', 'AbortError');
    if (error instanceof TypeError) throw new Error('Lost the connection to the scanner. Check that the program is still running.');
    throw error;
  } finally {
    state.elapsed = performance.now() - state.started;
  }
}

// ---------- tooltip ----------

function showTooltip(x, y, value, ...details) {
  const tip = $('tooltip');
  tip.replaceChildren(el('strong', '', value), ...details.filter(Boolean).map((text) => el('span', '', text)));
  tip.hidden = false;
  const box = tip.getBoundingClientRect();
  tip.style.left = `${Math.max(8, Math.min(x + 14, innerWidth - box.width - 8))}px`;
  tip.style.top = `${y + box.height + 22 > innerHeight ? Math.max(8, y - box.height - 10) : y + 14}px`;
}

function hideTooltip() {
  $('tooltip').hidden = true;
}

// ---------- port map ----------

class PortMap {
  constructor(canvas, maxHeight) {
    this.canvas = canvas;
    this.maxHeight = maxHeight;
    this.state = null;
    this.focus = -1; // index of the inspected port
    this.width = 0;
    new ResizeObserver(() => {
      if (canvas.clientWidth !== this.width) this.draw();
    }).observe(canvas);
    canvas.addEventListener('pointermove', (event) => {
      const box = canvas.getBoundingClientRect();
      this.inspect(this.cellAt(event.clientX - box.left, event.clientY - box.top), event.clientX, event.clientY);
    });
    for (const name of ['pointerleave', 'blur']) canvas.addEventListener(name, () => this.inspect(-1));
    canvas.addEventListener('keydown', (event) => this.key(event));
  }

  setState(state) {
    this.state = state;
    if (this.focus >= 0) hideTooltip();
    this.focus = -1;
    this.draw();
  }

  // layout picks the largest square size that keeps the map within maxHeight.
  layout() {
    this.width = this.canvas.clientWidth;
    const total = this.state.ports.length;
    for (const size of [18, 14, 12, 10, 8, 7, 6, 5, 4, 3]) {
      this.size = size;
      this.columns = Math.max(1, Math.floor(this.width / size));
      this.rows = Math.ceil(total / this.columns);
      if (this.rows * size <= this.maxHeight) break;
    }
    this.side = this.size - (this.size >= 10 ? 2 : 1);
  }

  position(i) {
    return [(i % this.columns) * this.size, Math.floor(i / this.columns) * this.size];
  }

  draw() {
    if (!this.state || !this.canvas.clientWidth) return;
    this.layout();
    const ratio = devicePixelRatio || 1;
    const height = this.rows * this.size;
    this.canvas.style.height = `${height}px`;
    this.canvas.width = Math.round(this.width * ratio);
    this.canvas.height = Math.round(height * ratio);
    const context = this.canvas.getContext('2d');
    context.scale(ratio, ratio);

    const style = getComputedStyle(document.documentElement);
    const colors = {};
    for (const [status] of LEGEND) colors[status] = style.getPropertyValue(`--${status.toLowerCase()}`).trim();
    const highlights = []; // marks that would be too small to notice
    for (let i = 0; i < this.state.ports.length; i++) {
      const [x, y] = this.position(i);
      const status = this.state.statusAt(i);
      // Silent ports are drawn smaller, so that open ports stand out among them.
      const side = status === 'TIMEOUT' && this.side >= 4 ? Math.round(this.side * 0.4) : this.side;
      const inset = (this.side - side) / 2;
      if (inset) {
        context.fillStyle = colors[PENDING];
        context.fillRect(x, y, this.side, this.side);
      }
      context.fillStyle = colors[colorGroup(status)];
      context.fillRect(x + inset, y + inset, side, side);
      if (this.side < 6 && (status === 'OPEN' || colorGroup(status) === 'ERROR')) highlights.push([x, y, status]);
    }
    for (const [x, y, status] of highlights) {
      const size = 7;
      const left = Math.max(1, Math.min(x + (this.side - size) / 2, this.width - size - 1));
      const top = Math.max(1, Math.min(y + (this.side - size) / 2, height - size - 1));
      context.fillStyle = style.getPropertyValue('--surface').trim();
      context.fillRect(left - 1, top - 1, size + 2, size + 2);
      context.fillStyle = colors[colorGroup(status)];
      context.fillRect(left, top, size, size);
    }
    if (this.focus >= 0) {
      const [x, y] = this.position(this.focus);
      context.strokeStyle = style.getPropertyValue('--ink').trim();
      context.lineWidth = 2;
      context.strokeRect(x, y, this.side, this.side);
      this.describe(this.focus); // the port may have a new result
    }
  }

  // cellAt returns the index of the port at x, y, or -1. On dense maps it prefers
  // an open port a few pixels away, because its mark is larger than its cell.
  cellAt(x, y) {
    if (!this.state) return -1;
    if (this.side < 6) {
      for (let distance = 0; distance <= 4; distance += 2) {
        for (const [dx, dy] of [[0, 0], [-distance, 0], [distance, 0], [0, -distance], [0, distance]]) {
          const near = this.exactCell(x + dx, y + dy);
          if (near >= 0 && this.state.statusAt(near) === 'OPEN') return near;
        }
      }
    }
    return this.exactCell(x, y);
  }

  exactCell(x, y) {
    const column = Math.floor(x / this.size);
    const i = Math.floor(y / this.size) * this.columns + column;
    return column >= 0 && column < this.columns && i >= 0 && i < this.state.ports.length ? i : -1;
  }

  // inspect shows the details of one port at screen position x, y.
  inspect(i, x, y) {
    const changed = i !== this.focus;
    this.focus = i;
    this.pointer = [x, y];
    if (i < 0) hideTooltip();
    else this.describe(i);
    if (changed) this.draw();
  }

  describe(i) {
    const port = this.state.ports[i];
    const result = this.state.results.get(port);
    const service = options.services[port];
    showTooltip(...this.pointer, `Port ${port}: ${STATUS_LABELS[this.state.statusAt(i)]}`,
      service && `Usually ${service}`,
      result && ['OPEN', 'CLOSED'].includes(result.status) && `Answered in ${result.ms.toFixed(1)} ms`);
  }

  key(event) {
    if (event.key === 'Escape') this.inspect(-1);
    if (!this.state) return;
    const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -this.columns, ArrowDown: this.columns }[event.key];
    if (!step) return;
    event.preventDefault();
    const next = this.focus < 0 ? 0 : Math.max(0, Math.min(this.state.ports.length - 1, this.focus + step));
    const box = this.canvas.getBoundingClientRect();
    const [x, y] = this.position(next);
    this.inspect(next, box.left + x, box.top + y);
  }
}

function fillLegend(list) {
  list.replaceChildren(...LEGEND.map(([status, label]) => {
    const item = el('li');
    item.append(el('i', `s-${status}`), label);
    return item;
  }));
}

// ---------- activity chart ----------

function svg(tag, attributes, text) {
  const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [name, value] of Object.entries(attributes)) node.setAttribute(name, value);
  if (text !== undefined) node.textContent = text;
  return node;
}

// niceMax returns a round, even axis maximum that is at least value.
function niceMax(value) {
  const power = 10 ** Math.floor(Math.log10(Math.max(value, 1)));
  return [1, 2, 4, 6, 8, 10].map((m) => m * power).find((m) => m >= value && m % 2 === 0);
}

function drawActivity(state) {
  const samples = state ? state.samples : [];
  $('activity').hidden = !state;
  const box = $('activity-chart');
  const width = box.clientWidth;
  if (samples.length < 2 || !width) {
    box.replaceChildren();
    return;
  }

  const [height, left, right, top, bottom] = [180, 44, 12, 10, 24];
  const maxTime = samples.at(-1).t || 1;
  const maxValue = niceMax(Math.max(...samples.map((s) => Math.max(s.active, s.limit))));
  const x = (t) => left + (t / maxTime) * (width - left - right);
  const y = (v) => top + (1 - v / maxValue) * (height - top - bottom);

  const chart = svg('svg', { viewBox: `0 0 ${width} ${height}`, role: 'img', 'aria-label': `Ports checked at once over time, up to ${state.peak}` });
  for (const value of [0, maxValue / 2, maxValue]) {
    chart.append(
      svg('line', { class: value ? 'grid' : 'base', x1: left, x2: width - right, y1: y(value), y2: y(value) }),
      svg('text', { x: left - 8, y: y(value) + 4, 'text-anchor': 'end' }, count(value)));
  }
  chart.append(
    svg('text', { x: left, y: height - 4 }, '0'),
    svg('text', { x: width - right, y: height - 4, 'text-anchor': 'end' }, duration(maxTime)));
  for (const [key, name] of [['limit', 'allowed'], ['active', 'running']]) {
    const points = samples.map((s) => `${x(s.t).toFixed(1)} ${y(s[key]).toFixed(1)}`);
    chart.append(svg('path', { class: name, d: `M${points.join('L')}` }));
  }

  const cross = svg('line', { class: 'cross', y1: top, y2: height - bottom, visibility: 'hidden' });
  chart.append(cross);
  chart.addEventListener('pointermove', (event) => {
    const t = ((event.clientX - chart.getBoundingClientRect().left - left) / (width - left - right)) * maxTime;
    const nearest = samples.reduce((a, b) => (Math.abs(b.t - t) < Math.abs(a.t - t) ? b : a));
    cross.setAttribute('x1', x(nearest.t));
    cross.setAttribute('x2', x(nearest.t));
    cross.setAttribute('visibility', 'visible');
    showTooltip(event.clientX, event.clientY, `${count(nearest.active)} running`, `${count(nearest.limit)} allowed`, `after ${duration(nearest.t)}`);
  });
  chart.addEventListener('pointerleave', () => {
    cross.setAttribute('visibility', 'hidden');
    hideTooltip();
  });
  box.replaceChildren(chart);
}

// ---------- results table ----------

const table = { sort: 'port', direction: 1, shown: PAGE_SIZE };
const serviceOf = (result) => options.services[result.port] || '';

function selectRows(state) {
  const filter = $('filter').value;
  const query = $('search').value.trim().toLowerCase();
  const rows = [...state.results.values()].filter((result) =>
    (!filter || colorGroup(result.status) === filter)
    && (!query || String(result.port).includes(query) || serviceOf(result).toLowerCase().includes(query)));

  const key = table.sort === 'service' ? serviceOf : (result) => result[table.sort];
  return rows.sort((a, b) => {
    const p = key(a);
    const q = key(b);
    if (typeof p !== 'string') return (p - q) * table.direction || a.port - b.port;
    // Ports without a known service stay at the end in both directions.
    return (p === '') - (q === '') || p.localeCompare(q) * table.direction || a.port - b.port;
  });
}

function drawTable(state) {
  const rows = state ? selectRows(state) : [];
  $('rows').replaceChildren(...rows.slice(0, table.shown).map((result) => {
    const row = el('tr');
    const status = el('td');
    status.append(el('i', `dot s-${colorGroup(result.status)}`), STATUS_LABELS[result.status]);
    row.append(
      el('td', '', String(result.port)),
      el('td', '', serviceOf(result) || '–'),
      status,
      el('td', 'num', result.status === 'TIMEOUT' ? '–' : `${result.ms.toFixed(1)} ms`),
      el('td', 'num', String(result.attempts)),
      el('td', 'details', result.error || ''));
    return row;
  }));

  let note;
  if (!state) note = 'Results appear here during a scan.';
  else if (rows.length) note = `Showing ${count(Math.min(table.shown, rows.length))} of ${count(rows.length)}.`;
  else if ($('search').value.trim()) note = 'No ports match this search.';
  else if ($('filter').value === 'OPEN') note = controller ? 'No open ports found yet.' : 'No open ports found.';
  else note = 'No ports with this status.';
  $('table-note').textContent = note;
  $('more').hidden = rows.length <= table.shown;
}

// ---------- export ----------

function download(name, type, text) {
  const link = el('a');
  link.href = URL.createObjectURL(new Blob([text], { type }));
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}

function exportRows(state) {
  return [...state.results.values()].sort((a, b) => a.port - b.port).map((r) => ({
    port: r.port, usual_service: serviceOf(r), status: r.status, latency_ms: r.ms, attempts: r.attempts, error: r.error || '',
  }));
}

function toCSV(state) {
  const columns = ['port', 'usual_service', 'status', 'latency_ms', 'attempts', 'error'];
  const quote = (value) => (/[",\r\n]/.test(value) ? `"${value.replaceAll('"', '""')}"` : value);
  const lines = exportRows(state).map((row) => columns.map((column) => quote(String(row[column]))).join(','));
  return [columns.join(','), ...lines, ''].join('\r\n');
}

function toJSON(state) {
  const { host, simulate, ...settings } = state.request;
  return JSON.stringify({
    target: simulate ? `simulated: ${simulate}` : host,
    complete: Boolean(state.final),
    duration_ms: Math.round(state.time()),
    ports_requested: state.ports.length,
    settings,
    results: exportRows(state),
  }, null, 2);
}

// ---------- form ----------

const scenarioOf = (id) => options.scenarios.find((scenario) => scenario.id === id);
const targetName = (request) => (request.simulate ? `${scenarioOf(request.simulate).name} (simulated)` : request.host);
const selectedAlgorithm = () => document.querySelector('#algorithm-radios input:checked').value;
const checkedAlgorithms = () => [...document.querySelectorAll('#algorithm-checks input:checked')].map((box) => box.value);

// readForm returns {ports, request}, or {problem: [field ID, message]}.
function readForm() {
  const { limits } = options;
  const simulate = $('target').value;
  const ports = parsePorts($('ports').value);
  const problems = [];
  const check = (id, ok, message) => {
    $(id).setAttribute('aria-invalid', String(!ok));
    if (!ok) problems.push([id, message]);
  };
  const checkNumber = (id, min, max, name) => {
    const value = $(id).valueAsNumber;
    check(id, Number.isInteger(value) && value >= min && value <= max, `${name} must be a whole number from ${min} to ${count(max)}.`);
    return value;
  };

  check('host', Boolean(simulate || $('host').value.trim()), 'Enter an address or hostname.');
  check('ports', Boolean(ports), 'Enter ports from 1 to 65535, such as 80,443 or 1-1024.');
  const workers = checkNumber('workers', 1, limits.workers, 'Maximum ports at once');
  const timeoutMs = checkNumber('timeout', limits.minTimeoutMs, limits.maxTimeoutMs, 'Timeout');
  const retries = checkNumber('retries', 0, limits.retries, 'Retries');
  if (problems.length) return { problem: problems[0] };
  return {
    ports,
    request: { host: $('host').value.trim(), simulate, ports: $('ports').value.trim(), order: $('order').value, workers, timeoutMs, retries },
  };
}

// worstCase returns the milliseconds needed if no port ever answers.
function worstCase({ ports, request }, algorithm) {
  const atOnce = algorithm === 'sequential' ? 1 : Math.min(request.workers, ports.length);
  return Math.ceil(ports.length / atOnce) * request.timeoutMs * (request.retries + 1);
}

function updateForm() {
  const simulate = $('target').value;
  $('host-field').hidden = Boolean(simulate);
  $('simulate-hint').hidden = !simulate;
  if (simulate) $('simulate-hint').textContent = `${scenarioOf(simulate).description} Every 20th port is open. Nothing is sent over the network.`;

  const form = readForm();
  const algorithms = mode === 'scan' ? [selectedAlgorithm()] : checkedAlgorithms();
  const longest = form.problem ? 0 : algorithms.reduce((sum, algorithm) => sum + worstCase(form, algorithm), 0);
  $('estimate').hidden = longest < 60000;
  $('estimate').textContent = `Could take up to about ${duration(longest)} if no port answers.`;
}

function showError(message, field) {
  $('form-error').textContent = message;
  $('form-error').hidden = !message;
  if (!field) return;
  const details = $(field).closest('details');
  if (details) details.open = true;
  $(field).focus();
}

function setRunning(running) {
  $('settings').disabled = running;
  $('tab-scan').disabled = $('tab-compare').disabled = running;
  $('start').hidden = running;
  $('stop').hidden = !running;
  $(running ? 'stop' : 'start').focus({ preventScroll: true });
}

// ---------- scan view ----------

let scan = null;
let map;

function drawNumbers() {
  const done = scan.results.size;
  const time = scan.time();
  $('n-open').textContent = count(scan.counts.OPEN);
  $('n-closed').textContent = count(scan.counts.CLOSED);
  $('n-timeout').textContent = count(scan.counts.TIMEOUT);
  $('n-error').textContent = count(scan.counts.ERROR);
  $('n-time').textContent = duration(time);
  $('n-speed').textContent = done ? count(Math.round(done / (Math.max(time, 1) / 1000))) : '–';
  const percent = (done / scan.ports.length) * 100;
  $('progress').setAttribute('aria-valuenow', Math.floor(percent));
  $('progress').firstElementChild.style.width = `${percent}%`;
}

const drawScanSoon = throttle(() => {
  drawNumbers();
  map.draw();
  drawActivity(scan);
}, 60);
const drawTableSoon = throttle(() => drawTable(scan), 300);

async function startScan(form) {
  const algorithm = selectedAlgorithm();
  const name = targetName(form.request);
  const total = count(form.ports.length);
  scan = new ScanState({ ...form.request, algorithm }, form.ports);
  table.shown = PAGE_SIZE;
  $('scan-title').textContent = `Scanning ${name}`;
  $('scan-status').textContent = `${title(algorithm)} algorithm, ${total} ports.`;
  $('csv').disabled = $('json').disabled = true;
  map.setState(scan);
  drawActivity(scan);
  drawTable(scan);

  const clock = setInterval(drawNumbers, 100);
  let heading;
  let status;
  try {
    await runScan(scan, controller.signal, () => {
      drawScanSoon();
      drawTableSoon();
    });
    heading = `Scanned ${name}`;
    status = `${title(algorithm)} finished ${total} ports in ${duration(scan.time())}, with up to ${count(scan.peak)} at once.`;
    if (scan.corrected) status += ` Rechecking corrected ${count(scan.corrected)} of them.`;
  } catch (error) {
    if (error.name === 'AbortError') {
      heading = `Stopped scanning ${name}`;
      status = `${count(scan.results.size)} of ${total} ports were scanned.`;
    } else {
      heading = `Could not scan ${name}`;
      status = error.message;
    }
  }
  clearInterval(clock);
  controller = null;
  $('scan-title').textContent = heading;
  $('scan-status').textContent = status;
  $('csv').disabled = $('json').disabled = !scan.results.size;
  drawNumbers();
  map.draw();
  drawActivity(scan);
  drawTable(scan);
}

// ---------- compare view ----------

let comparison = []; // one entry per algorithm
let skip = null; // stops only the running algorithm

function createEntry(algorithm, ports) {
  const card = el('section', 'card');
  const head = el('div', 'card-head');
  const skipButton = el('button', 'button', 'Skip');
  const status = el('p', '', 'Waiting');
  const canvas = el('canvas');
  canvas.height = 1;
  canvas.setAttribute('role', 'img');
  canvas.setAttribute('aria-label', `${title(algorithm)} port map. The details table lists the totals.`);
  skipButton.type = 'button';
  skipButton.hidden = true;
  skipButton.setAttribute('aria-label', `Skip ${title(algorithm)}`);
  skipButton.addEventListener('click', () => skip.abort());
  head.append(el('h3', '', title(algorithm)), skipButton);
  card.append(head, status, canvas);
  const entry = { algorithm, card, status, skipButton, map: new PortMap(canvas, 200), state: new ScanState({}, ports), missed: 0 };
  entry.map.state = entry.state; // drawn once the card is on the page
  return entry;
}

async function runEntry(entry, form, stop) {
  const { ports, request } = form;
  const state = new ScanState({ ...request, algorithm: entry.algorithm }, ports);
  const summary = () => `${count(state.counts.OPEN)} open, ${duration(state.time())}`;
  entry.state = state;
  entry.map.setState(state);
  entry.skipButton.hidden = false;
  skip = new AbortController();
  const clock = setInterval(() => {
    entry.status.textContent = `${Math.floor((state.results.size / ports.length) * 100)}%, ${summary()}`;
  }, 100);
  try {
    await runScan(state, AbortSignal.any([stop.signal, skip.signal]), throttle(() => entry.map.draw(), 60));
    entry.status.textContent = summary();
  } catch (error) {
    entry.status.textContent = 'Failed';
    if (error.name !== 'AbortError') throw error;
    entry.status.textContent = stop.signal.aborted ? 'Stopped' : 'Skipped';
  } finally {
    clearInterval(clock);
    entry.skipButton.hidden = true;
    entry.map.draw();
  }
}

async function startComparison(form) {
  const stop = controller;
  const name = targetName(form.request);
  $('compare-results').hidden = true;
  $('compare-title').textContent = `Comparing on ${name}`;
  comparison = checkedAlgorithms().map((algorithm) => createEntry(algorithm, form.ports));
  $('cards').replaceChildren(...comparison.map((entry) => entry.card));
  for (const entry of comparison) entry.map.draw();

  let failure = '';
  for (const entry of comparison) {
    if (stop.signal.aborted || failure) {
      entry.status.textContent = 'Not run';
      continue;
    }
    $('compare-status').textContent = `Running ${title(entry.algorithm)}.`;
    try {
      await runEntry(entry, form, stop);
    } catch (error) {
      failure = error.message;
    }
  }
  controller = null;
  const verdict = drawComparison();
  $('compare-title').textContent = `${stop.signal.aborted ? 'Stopped comparing' : 'Compared'} on ${name}`;
  $('compare-status').textContent = failure || verdict;
}

// drawComparison shows the finished algorithms and returns a one-line verdict.
function drawComparison() {
  const finished = comparison.filter((entry) => entry.state.final);
  $('compare-results').hidden = !finished.length;
  if (!finished.length) return 'No algorithm finished.';

  const found = new Set();
  for (const { state } of finished) {
    for (const result of state.results.values()) if (result.status === 'OPEN') found.add(result.port);
  }
  for (const entry of finished) entry.missed = found.size - entry.state.counts.OPEN;

  drawBars($('bars-time'), finished, ({ state }) => state.time(), duration);
  drawBars($('bars-open'), finished, ({ state }) => state.counts.OPEN, count);
  $('compare-rows').replaceChildren(...finished.map(({ algorithm, state, missed }) => {
    const { OPEN, CLOSED, TIMEOUT } = state.counts;
    const row = el('tr');
    row.append(el('td', '', title(algorithm)),
      ...[duration(state.time()), ...[OPEN, missed, CLOSED, TIMEOUT, state.peak].map(count)].map((text) => el('td', 'num', text)));
    return row;
  }));

  if (finished.length < 2) return 'Finish at least two algorithms to compare them.';
  if (!found.size) return 'No open ports found.';
  const complete = finished.filter((entry) => !entry.missed).sort((a, b) => a.state.time() - b.state.time());
  if (!complete.length) return 'No single algorithm found every open port.';
  return `${title(complete[0].algorithm)} was the fastest to find all ${count(found.size)} open ports.`;
}

function drawBars(container, entries, valueOf, format) {
  const max = Math.max(...entries.map(valueOf)) || 1;
  container.replaceChildren(...entries.flatMap((entry) => {
    const value = valueOf(entry);
    const row = el('div', 'row');
    const bar = el('i');
    bar.style.width = `${(value / max) * 80}%`; // leaves room for the label
    row.append(bar, el('span', '', format(value)));
    row.addEventListener('pointermove', (event) => showTooltip(event.clientX, event.clientY, format(value), title(entry.algorithm),
      `${count(entry.state.counts.OPEN)} open found, ${count(entry.missed)} missed`));
    row.addEventListener('pointerleave', hideTooltip);
    return [el('span', '', title(entry.algorithm)), row];
  }));
}

// ---------- start-up ----------

function setMode(next) {
  mode = next;
  for (const name of ['scan', 'compare']) {
    $(`tab-${name}`).setAttribute('aria-selected', String(name === mode));
    $(`tab-${name}`).tabIndex = name === mode ? 0 : -1;
    $(`view-${name}`).hidden = name !== mode;
  }
  $('algorithm-radios').hidden = mode !== 'scan';
  $('algorithm-checks').hidden = mode !== 'compare';
  $('start').textContent = mode === 'scan' ? 'Start scan' : 'Start comparison';
  showError('');
  updateForm();
  redraw();
}

function redraw() {
  map.draw();
  drawActivity(scan);
  for (const entry of comparison) entry.map.draw();
}

async function submit(event) {
  event.preventDefault();
  if (controller) return;
  const form = readForm();
  if (form.problem) {
    showError(form.problem[1], form.problem[0]);
    return;
  }
  if (mode === 'compare' && !checkedAlgorithms().length) {
    showError('Choose at least one algorithm.');
    return;
  }
  showError('');
  controller = new AbortController();
  setRunning(true);
  try {
    await (mode === 'scan' ? startScan(form) : startComparison(form));
  } finally {
    controller = null;
    setRunning(false);
  }
}

function algorithmChoice(type, { id, description }, checked) {
  const label = el('label');
  const input = el('input');
  input.type = type;
  input.name = type === 'radio' ? 'algorithm' : 'compare';
  input.value = id;
  input.checked = checked;
  label.append(input, el('b', '', title(id)), el('small', '', description));
  return label;
}

function fillForm() {
  const { defaults, limits } = options;
  const simulated = el('optgroup');
  simulated.label = 'Simulated (no network traffic)';
  simulated.append(...options.scenarios.map((scenario) => new Option(scenario.name, scenario.id)));
  $('target').append(simulated);
  $('order').append(...options.orders.map((order) => new Option(ORDER_LABELS[order] || order, order)));
  $('order').value = defaults.order;
  for (const [id, value, min, max] of [
    ['workers', defaults.workers, 1, limits.workers],
    ['timeout', defaults.timeoutMs, limits.minTimeoutMs, limits.maxTimeoutMs],
    ['retries', defaults.retries, 0, limits.retries],
  ]) Object.assign($(id), { min, max, value });
  for (const algorithm of options.algorithms) {
    $('algorithm-radios').append(algorithmChoice('radio', algorithm, algorithm.id === defaults.algorithm));
    $('algorithm-checks').append(algorithmChoice('checkbox', algorithm, algorithm.id !== 'sequential'));
  }
}

function listen() {
  $('form').addEventListener('submit', submit);
  $('form').addEventListener('input', updateForm);
  $('stop').addEventListener('click', () => controller && controller.abort());
  $('target').addEventListener('change', () => {
    if ($('target').value) $('ports').value = '1-1000';
    updateForm();
  });
  for (const button of document.querySelectorAll('[data-preset]')) {
    button.addEventListener('click', () => {
      const { preset } = button.dataset;
      $('ports').value = preset === 'common' ? [...options.commonPorts].sort((a, b) => a - b).join(',') : preset;
      updateForm();
    });
  }

  for (const [name, other] of [['scan', 'compare'], ['compare', 'scan']]) {
    $(`tab-${name}`).addEventListener('click', () => setMode(name));
    $(`tab-${name}`).addEventListener('keydown', (event) => {
      if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
      setMode(other);
      $(`tab-${other}`).focus();
    });
  }

  for (const id of ['filter', 'search']) {
    $(id).addEventListener('input', () => {
      table.shown = PAGE_SIZE;
      drawTable(scan);
    });
  }
  for (const button of document.querySelectorAll('[data-sort]')) {
    button.addEventListener('click', () => {
      table.direction = table.sort === button.dataset.sort ? -table.direction : 1;
      table.sort = button.dataset.sort;
      for (const header of document.querySelectorAll('th[aria-sort]')) header.removeAttribute('aria-sort');
      button.closest('th').setAttribute('aria-sort', table.direction > 0 ? 'ascending' : 'descending');
      drawTable(scan);
    });
  }
  $('more').addEventListener('click', () => {
    table.shown += PAGE_SIZE;
    drawTable(scan);
  });
  $('csv').addEventListener('click', () => download('scan.csv', 'text/csv', toCSV(scan)));
  $('json').addEventListener('click', () => download('scan.json', 'application/json', toJSON(scan)));

  matchMedia('(prefers-color-scheme: dark)').addEventListener('change', redraw);
  addEventListener('resize', throttle(() => drawActivity(scan), 100));
}

async function main() {
  options = await (await fetch('/api/options')).json();
  fillForm();
  fillLegend($('legend'));
  fillLegend($('compare-legend'));
  map = new PortMap($('map'), 420);
  listen();
  updateForm();
}

main().catch(() => showError('Could not reach the scanner. Check that the program is still running, then reload this page.'));
