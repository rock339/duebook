import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { waitFor } from '@testing-library/dom';
import { vi } from 'vitest';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const vueSource = readFileSync(resolve(root, 'web/vendor/vue.global.prod.js'), 'utf8');
const appSource = readFileSync(resolve(root, 'web/app.js'), 'utf8');
const indexHTML = readFileSync(resolve(root, 'web/index.html'), 'utf8');

const bodyMarkup = indexHTML
  .slice(indexHTML.indexOf('<body>') + '<body>'.length, indexHTML.indexOf('</body>'))
  .replace(/<script[\s\S]*?<\/script>/g, '');

let vueLoaded = false;

export function today() {
  const d = new Date();
  const month = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${d.getFullYear()}-${month}-${day}`;
}

export function currentMonth() {
  return today().slice(0, 7);
}

export function json(body, status = 200) {
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: { get: () => null },
    text: async () => (body === undefined || body === null ? '' : JSON.stringify(body))
  };
}

export function list(data) {
  return { data, meta: { next_cursor: '', has_more: false } };
}

const categories = [
  { id: 'cat_food', name: '餐饮', kind: 'expense' },
  { id: 'cat_subscription', name: '订阅服务', kind: 'expense' },
  { id: 'cat_shopping', name: '购物', kind: 'expense' },
  { id: 'cat_salary', name: '工资', kind: 'income' }
];

const currencies = [
  { code: 'CNY', name: '人民币', symbol: '¥', exponent: 2 },
  { code: 'USD', name: '美元', symbol: '$', exponent: 2 }
];

const account = {
  id: 'acc_cash', name: '现金', type: 'cash', currency_code: 'CNY',
  opening_balance_minor: 0, balance_minor: 100000, version: 1
};

const adminUser = {
  id: 'usr_admin', email: 'admin@example.com', display_name: '管理员',
  role: 'admin', status: 'active', ledger_id: 'ledger_default',
  created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z', version: 1
};

function defaultRoutes(state) {
  return {
    'GET /setup/status': {
      needs_setup: false,
      allow_registration: true,
      site_name: 'Duebook',
      version: '0.2.0'
    },
    'GET /auth/me': { user: adminUser, session_id: 'sess_current', bootstrap: false },
    'POST /auth/login': ({ options }) => {
      const payload = JSON.parse(options.body);
      return {
        token: 'session-token', expires_at: '2027-01-01T00:00:00Z',
        session_id: 'sess_current',
        user: { ...adminUser, email: payload.email || adminUser.email }
      };
    },
    'POST /auth/register': ({ options }) => {
      const payload = JSON.parse(options.body);
      return {
        token: 'session-token', expires_at: '2027-01-01T00:00:00Z',
        session_id: 'sess_current',
        user: { ...adminUser, email: payload.email, role: 'user' }
      };
    },
    'POST /setup': ({ options }) => {
      const payload = JSON.parse(options.body);
      return {
        token: 'session-token', expires_at: '2027-01-01T00:00:00Z',
        session_id: 'sess_current',
        user: { ...adminUser, email: payload.email }
      };
    },
    'POST /auth/logout': {},
    'POST /auth/password': {},
    'GET /auth/sessions': {
      data: [
        {
          id: 'sess_current', user_id: adminUser.id, user_agent: 'Chrome on Linux',
          ip: '127.0.0.1', created_at: '2026-12-15T01:00:00Z',
          last_seen_at: '2026-12-15T02:00:00Z', expires_at: '2027-01-14T01:00:00Z',
          current: true
        },
        {
          id: 'sess_old', user_id: adminUser.id, user_agent: 'Safari on iPhone',
          ip: '192.168.1.9', created_at: '2026-12-10T01:00:00Z',
          last_seen_at: '2026-12-11T02:00:00Z', expires_at: '2027-01-09T01:00:00Z',
          current: false
        }
      ],
      meta: { total: 2 }
    },
    'DELETE /auth/sessions/sess_old': {},
    'GET /admin/users': {
      data: [adminUser],
      meta: { page: 1, limit: 20, total: 1, has_more: false }
    },
    'POST /admin/users': ({ options }) => {
      const payload = JSON.parse(options.body);
      return {
        id: 'usr_new', email: payload.email, display_name: payload.display_name || '新用户',
        role: payload.role || 'user', status: 'active', ledger_id: 'ledger_new',
        version: 1, created_at: '2026-12-15T00:00:00Z', updated_at: '2026-12-15T00:00:00Z'
      };
    },
    'GET /admin/settings': {
      site_name: 'Duebook', allow_registration: true, session_ttl_days: 30,
      login_max_failures: 5, login_lockout_minutes: 15,
      updated_at: '2026-12-15T00:00:00Z', updated_by: 'usr_admin'
    },
    'PATCH /admin/settings': ({ options }) => {
      const payload = JSON.parse(options.body);
      return {
        site_name: payload.site_name ?? 'Duebook',
        allow_registration: payload.allow_registration ?? true,
        session_ttl_days: payload.session_ttl_days ?? 30,
        login_max_failures: payload.login_max_failures ?? 5,
        login_lockout_minutes: payload.login_lockout_minutes ?? 15,
        updated_at: '2026-12-15T00:00:00Z', updated_by: adminUser.id
      };
    },
    'GET /admin/audit': {
      data: [{
        id: 'audit_1', actor_user_id: adminUser.id, action: 'auth.login',
        entity_type: 'user', entity_id: adminUser.id, detail: '{}',
        ip: '127.0.0.1', created_at: '2026-12-15T01:00:00Z'
      }],
      meta: { page: 1, limit: 20, total: 1, has_more: false }
    },
    'GET /ledger': { id: 'ledger_default', name: '我的账本', base_currency: 'CNY', timezone: 'Asia/Shanghai', version: 1 },
    'GET /accounts': () => list([account]),
    'GET /categories': () => list(categories),
    'GET /currencies': () => list(currencies),
    'GET /subscriptions': () => list(state.subscriptions),
    'GET /transactions': () => list(state.transactions),
    'GET /occurrences': () => list([]),
    'GET /budgets/usage': () => list([]),
    'GET /notifications': () => ({ data: [], meta: { unread_count: 0 } }),
    'GET /fx-rates/latest': () => ({ base: 'CNY', rates: [] }),
    'GET /reports/summary': () => list([
      { bucket: currentMonth(), income_minor: 0, expense_minor: 0, net_minor: 0 }
    ]),
    'GET /reports/categories': () => list([]),
    'GET /reports/subscriptions/forecast': () => ({
      currency: 'CNY', monthly_equivalent_minor: 0, months: [], total_committed_minor: 0,
      assumption: '', excluded: []
    }),
    'GET /reports/trend': () => list(
      Array.from({ length: 12 }, (_, i) => ({
        bucket: `2026-${String(i + 1).padStart(2, '0')}`,
        income_minor: 0,
        expense_minor: 0,
        net_minor: 0
      }))
    ),
    'GET /reports/categories/compare': () => ({
      from: `${currentMonth()}-01`, to: `${currentMonth()}-31`,
      data: [], meta: { previous_from: '2025-01-01', previous_to: '2025-01-31' }
    }),
    'GET /reports/subscriptions/costs': () => ({
      currency: 'CNY', total_annual_base_minor: 0, monthly_equivalent_minor: 0, items: []
    }),
    'GET /reports/cashflow': () => ({
      currency: 'CNY', points: [], baseline_income_minor: 0,
      baseline_other_minor: 0, assumption: ''
    }),
    'POST /transactions': ({ options }) => {
      const payload = JSON.parse(options.body);
      const tx = {
        id: 'tx_created', ...payload, currency_code: 'CNY', base_amount_minor: payload.amount_minor,
        status: 'posted', fx_pending: false, version: 1
      };
      state.transactions.unshift(tx);
      return tx;
    },
    'POST /subscriptions': ({ options }) => {
      const payload = JSON.parse(options.body);
      const sub = {
        id: 'sub_created', ...payload, status: 'active', next_due_date: payload.anchor_date,
        next_three: [payload.anchor_date], version: 1
      };
      state.subscriptions.push(sub);
      return sub;
    }
  };
}

export async function renderApp(overrides = {}, options = {}) {
  const authenticated = options.authenticated !== false;
  document.body.innerHTML = bodyMarkup;
  localStorage.clear();
  if (authenticated) {
    localStorage.setItem('ledger_token', 'session-token');
  }
  if (!vueLoaded) {
    (0, eval)(vueSource);
    vueLoaded = true;
  }

  const state = { transactions: [], subscriptions: [] };
  const routes = { ...defaultRoutes(state), ...overrides };
  const calls = [];

  globalThis.fetch = vi.fn(async (url, options = {}) => {
    const method = (options.method || 'GET').toUpperCase();
    const path = String(url).replace(/^\/api\/v1/, '').split('?')[0];
    calls.push({ url: String(url), path, method, options });

    const handler = routes[`${method} ${path}`];
    if (handler === undefined) {
      return json({ code: 'not_found', detail: `unmocked ${method} ${path}` }, 404);
    }
    const value = typeof handler === 'function' ? handler({ url, options, path, method }) : handler;
    return json(value, method === 'POST' ? 201 : 200);
  });

  (0, eval)(appSource);

  await waitFor(() => {
    if (!authenticated) {
      const card = document.querySelector('.auth-card');
      if (!card || card.textContent.includes('正在检查')) {
        throw new Error('auth screen is not ready');
      }
      return;
    }
    if (!document.querySelector('.metric-card')) {
      throw new Error('app did not finish its first render');
    }
    // Wait for the initial loadAll() round-trip so forms see accounts/categories.
    const labels = [...document.querySelectorAll('.metric-label')]
      .map((node) => node.textContent.trim());
    if (!labels.some((label) => label.startsWith('现金 ·'))) {
      throw new Error('accounts were not loaded yet');
    }
  });

  return { calls, state, routes };
}

export function callsTo(app, method, path) {
  return app.calls.filter((call) => call.method === method && call.path === path);
}
