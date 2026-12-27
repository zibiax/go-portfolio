import { mount } from 'svelte';
import RepoRow from './RepoRow.svelte';

// ---------------------------------------------------------------------------
// Services: live status from /status, refreshed every minute while visible
// ---------------------------------------------------------------------------

const hostRows = [...document.querySelectorAll('.host[data-host]')];
const checkedAt = document.getElementById('checked-at');
const labNames = [...document.querySelectorAll('.lab-name[data-probe]')];
const labReadings = [...document.querySelectorAll('.lab-readings[data-instance]')];

// Repository name -> host it's deployed on, for the "live" chips in projects.
const liveHosts = Object.fromEntries(
    hostRows.filter((row) => row.dataset.repo).map((row) => [row.dataset.repo, row.dataset.host])
);

const SPINNER = ['|', '/', '-', '\\'];
const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
let spinnerTimer = null;
let firstCheck = true;

function startSpinner() {
    if (reduceMotion) return;
    let frame = 0;
    spinnerTimer = setInterval(() => {
        frame = (frame + 1) % SPINNER.length;
        for (const row of hostRows) {
            const text = row.querySelector('.host-status[data-state="pending"] .host-status-text');
            if (text) text.textContent = `checking ${SPINNER[frame]}`;
        }
    }, 120);
}

function duration(seconds) {
    const s = Math.max(0, Math.round(seconds));
    const d = Math.floor(s / 86400);
    const h = Math.floor((s % 86400) / 3600);
    const m = Math.floor((s % 3600) / 60);
    if (d > 0) return h > 0 ? `${d}d ${h}h` : `${d}d`;
    if (h > 0) return m > 0 ? `${h}h ${m}m` : `${h}h`;
    return `${Math.max(m, 1)}m`;
}

function el(tag, className, text) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined) node.textContent = text;
    return node;
}

function renderHost(row, status, index) {
    const line = row.querySelector('.host-status');
    const text = line.querySelector('.host-status-text');
    text.replaceChildren();

    if (!status) {
        line.dataset.state = 'unknown';
        text.append('no data');
        return;
    }

    line.dataset.state = status.up ? 'up' : 'down';
    text.append(el('span', 'state-word', status.up ? 'up' : 'down'));
    if (status.up && status.latencyMs) {
        text.append(` ${status.latencyMs} ms`);
    }
    if (!status.up) {
        text.append(' not answering');
    }
    if (status.startedAt) {
        const since = (Date.now() - new Date(status.startedAt).getTime()) / 1000;
        text.append(`, running ${duration(since)}`);
    }

    if (firstCheck) {
        line.style.setProperty('--i', index);
        line.classList.add('just-checked');
    }
}

// A text meter like htop's: [|||||     ]
function meter(fraction, warmAt, hotAt) {
    const width = 10;
    const f = Math.min(Math.max(fraction, 0), 1);
    // At least one bar for any non-zero reading, so "idle" still reads as a meter.
    const filled = f > 0 ? Math.max(1, Math.round(f * width)) : 0;
    const wrap = el('span', 'meter');
    wrap.setAttribute('aria-hidden', 'true');
    const fill = el('span', 'meter-fill', '|'.repeat(filled));
    if (f >= hotAt) fill.classList.add('is-hot');
    else if (f >= warmAt) fill.classList.add('is-warm');
    wrap.append('[', fill, ' '.repeat(width - filled), ']');
    return wrap;
}

function reading(label, value, meterNode) {
    const item = el('div', 'reading');
    const dd = el('dd');
    if (meterNode) dd.append(meterNode);
    dd.append(value);
    item.append(el('dt', '', label), dd);
    return item;
}

const STATE_TITLES = { up: 'up', down: 'not answering', unknown: '' };

function renderMachines(machines = {}) {
    for (const name of labNames) {
        const m = machines[name.dataset.probe];
        const state = !m ? 'unknown' : m.up ? 'up' : 'down';
        name.dataset.state = state;
        name.title = STATE_TITLES[state];
    }

    for (const dl of labReadings) {
        const m = machines[dl.dataset.instance];
        const items = [];
        if (m && m.up) {
            if (m.uptimeSeconds != null) items.push(reading('up', duration(m.uptimeSeconds)));
            if (m.cpuPercent != null) {
                items.push(reading('cpu', `${m.cpuPercent.toFixed(1)}%`, meter(m.cpuPercent / 100, 0.6, 0.85)));
            }
            if (m.memPercent != null) {
                items.push(reading('mem', `${Math.round(m.memPercent)}%`, meter(m.memPercent / 100, 0.75, 0.9)));
            }
            if (m.tempC != null) {
                // The Pi 5 starts throttling at 85 °C.
                items.push(reading('temp', `${Math.round(m.tempC)} °C`, meter(m.tempC / 85, 0.75, 0.9)));
            }
            if (m.containers != null) items.push(reading('containers', String(m.containers)));
            if (m.pods != null) items.push(reading('pods', String(m.pods)));
        }
        dl.replaceChildren(...items);
    }
}

async function refreshStatus() {
    try {
        const response = await fetch('/status');
        if (!response.ok) throw new Error(`status ${response.status}`);
        const report = await response.json();

        const byHost = Object.fromEntries((report.services || []).map((s) => [s.host, s]));
        hostRows.forEach((row, i) => renderHost(row, byHost[row.dataset.host], i));
        renderMachines(report.machines);

        if (checkedAt && report.checkedAt) {
            const t = new Date(report.checkedAt);
            checkedAt.textContent = `checked ${t.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })}`;
        }
    } catch (error) {
        console.error('Error loading status:', error);
        hostRows.forEach((row, i) => renderHost(row, null, i));
        renderMachines();
    } finally {
        firstCheck = false;
        clearInterval(spinnerTimer);
    }
}

if (hostRows.length > 0) {
    startSpinner();
    refreshStatus();
    setInterval(() => {
        if (document.visibilityState === 'visible') refreshStatus();
    }, 60_000);
}

// ---------------------------------------------------------------------------
// Projects
// ---------------------------------------------------------------------------

const list = document.getElementById('projects');
const projectsStatus = document.getElementById('projects-status');
const loadMore = document.getElementById('load-more');

let nextPage = 1;
let loading = false;

function setProjectsStatus(message, isError = false) {
    if (!projectsStatus) return;
    projectsStatus.textContent = message || '';
    projectsStatus.hidden = !message;
    projectsStatus.classList.toggle('projects-status--error', isError);
}

async function loadPage() {
    if (loading) return;
    loading = true;

    if (loadMore) {
        loadMore.disabled = true;
        loadMore.textContent = 'loading';
    }
    setProjectsStatus(nextPage === 1 ? 'loading projects' : '');

    try {
        const response = await fetch(`/projects?page=${nextPage}`);
        if (!response.ok) {
            throw new Error(`the server answered ${response.status}`);
        }

        const { projects = [], hasMore = false } = await response.json();

        if (projects.length === 0 && nextPage === 1) {
            setProjectsStatus('no public projects yet');
        } else {
            setProjectsStatus('');
            for (const project of projects) {
                mount(RepoRow, {
                    target: list,
                    props: { project, liveHost: liveHosts[project.name] || '' }
                });
            }
        }

        nextPage += 1;
        list.setAttribute('aria-busy', 'false');
        if (loadMore) {
            loadMore.hidden = !hasMore;
            loadMore.disabled = false;
            loadMore.textContent = 'show more projects';
        }
    } catch (error) {
        console.error('Error loading projects:', error);
        setProjectsStatus(`couldn't load projects from GitHub: ${error.message}`, true);
        list.setAttribute('aria-busy', 'false');
        if (loadMore) {
            loadMore.hidden = false;
            loadMore.disabled = false;
            loadMore.textContent = 'try again';
        }
    } finally {
        loading = false;
    }
}

if (list) {
    loadMore?.addEventListener('click', loadPage);
    loadPage();
}
