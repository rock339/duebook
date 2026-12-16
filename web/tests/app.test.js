import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/dom';
import { callsTo, currentMonth, list, renderApp, today } from './appHarness.js';

async function switchTab(name, heading = name) {
  fireEvent.click(screen.getByRole('button', { name }));
  await waitFor(() => {
    if (!screen.queryByRole('heading', { name: heading })) {
      throw new Error(`tab ${name} did not become visible`);
    }
  });
}

describe('Web 端到端交互（真实 app.js + 假 API）', () => {
  it('邮箱密码登录：保存会话令牌并加载账本', async () => {
    const app = await renderApp({}, { authenticated: false });

    fireEvent.input(screen.getByLabelText('邮箱'), { target: { value: 'admin@example.com' } });
    fireEvent.input(screen.getByLabelText('密码'), { target: { value: 'password123' } });
    fireEvent.click(screen.getByRole('button', { name: '登录' }));

    await waitFor(() => expect(callsTo(app, 'POST', '/auth/login').length).toBe(1));
    const body = JSON.parse(callsTo(app, 'POST', '/auth/login')[0].options.body);
    expect(body).toEqual({ email: 'admin@example.com', password: 'password123' });

    await waitFor(() => {
      expect(localStorage.getItem('ledger_token')).toBe('session-token');
      expect(document.querySelector('.metric-card')).toBeTruthy();
    });
    expect(document.querySelector('.user-chip').textContent).toContain('管理员');
  });

  it('首次启动：创建管理员后直接进入账本', async () => {
    const app = await renderApp({
      'GET /setup/status': {
        needs_setup: true, allow_registration: false, site_name: 'Duebook', version: '0.2.0'
      }
    }, { authenticated: false });

    expect(await screen.findByText('首次启动：创建第一个管理员。该账号拥有全部权限。')).toBeTruthy();
    fireEvent.input(screen.getByLabelText('邮箱'), { target: { value: 'owner@example.com' } });
    fireEvent.input(screen.getByLabelText('密码（至少 8 位）'), { target: { value: 'password123' } });
    fireEvent.input(screen.getByLabelText('显示名称'), { target: { value: 'Owner' } });
    fireEvent.click(screen.getByRole('button', { name: '创建管理员并开始' }));

    await waitFor(() => expect(callsTo(app, 'POST', '/setup').length).toBe(1));
    const body = JSON.parse(callsTo(app, 'POST', '/setup')[0].options.body);
    expect(body).toMatchObject({
      email: 'owner@example.com',
      password: 'password123',
      display_name: 'Owner',
      ledger_name: '我的账本',
      base_currency: 'CNY'
    });
    await waitFor(() => expect(document.querySelector('.metric-card')).toBeTruthy());
  });

  it('我的账户：展示会话并吊销非当前会话', async () => {
    const app = await renderApp();
    await switchTab('我的', '我的账户');

    await waitFor(() => expect(callsTo(app, 'GET', '/auth/sessions').length).toBe(1));
    const device = await screen.findByText('Safari on iPhone');
    const row = device.closest('tr');
    fireEvent.click(within(row).getByRole('button', { name: '吊销' }));

    await waitFor(() => expect(callsTo(app, 'DELETE', '/auth/sessions/sess_old').length).toBe(1));
    expect(await screen.findByText('会话已吊销')).toBeTruthy();
  });

  it('管理后台：加载用户、设置与审计并保存设置', async () => {
    const app = await renderApp();
    await switchTab('管理', '管理后台');

    await waitFor(() => {
      expect(callsTo(app, 'GET', '/admin/users').length).toBe(1);
      expect(callsTo(app, 'GET', '/admin/settings').length).toBe(1);
      expect(callsTo(app, 'GET', '/admin/audit').length).toBe(1);
    });
    await waitFor(() => {
      expect(screen.getAllByText('admin@example.com').length).toBeGreaterThan(0);
    });

    fireEvent.click(screen.getByRole('button', { name: '系统设置' }));
    const siteName = await screen.findByLabelText('站点名称');
    fireEvent.input(siteName, { target: { value: '家庭账本' } });
    fireEvent.submit(siteName.closest('form'));

    await waitFor(() => expect(callsTo(app, 'PATCH', '/admin/settings').length).toBe(1));
    const body = JSON.parse(callsTo(app, 'PATCH', '/admin/settings')[0].options.body);
    expect(body.site_name).toBe('家庭账本');
    expect(await screen.findByText('设置已保存')).toBeTruthy();
  });

  it('管理后台：创建独立用户', async () => {
    const app = await renderApp();
    await switchTab('管理', '管理后台');

    const email = await screen.findByLabelText('新用户邮箱');
    fireEvent.input(email, { target: { value: 'member@example.com' } });
    fireEvent.input(screen.getByLabelText('显示名称'), { target: { value: '成员' } });
    fireEvent.input(screen.getByLabelText('初始密码（至少 8 位）'), {
      target: { value: 'password123' }
    });
    fireEvent.submit(email.closest('form'));

    await waitFor(() => expect(callsTo(app, 'POST', '/admin/users').length).toBe(1));
    const body = JSON.parse(callsTo(app, 'POST', '/admin/users')[0].options.body);
    expect(body).toMatchObject({
      email: 'member@example.com',
      password: 'password123',
      display_name: '成员',
      role: 'user'
    });
    expect(await screen.findByText('用户已创建')).toBeTruthy();
  });

  it('记一笔：金额按账户币种转最小单位并提交分类与账户', async () => {
    const app = await renderApp();

    await switchTab('流水');
    fireEvent.click(await screen.findByRole('button', { name: '记一笔' }));
    const amount = await waitFor(() => {
      const el = document.querySelector('#tx-amount');
      if (!el) throw new Error('transaction form is not rendered yet');
      return el;
    });

    fireEvent.input(amount, { target: { value: '12.50' } });
    fireEvent.change(document.querySelector('#tx-category'), { target: { value: 'cat_food' } });
    fireEvent.change(document.querySelector('#tx-account'), { target: { value: 'acc_cash' } });
    fireEvent.input(document.querySelector('#tx-date'), { target: { value: today() } });
    fireEvent.input(document.querySelector('#tx-payee'), { target: { value: '楼下咖啡' } });

    fireEvent.submit(amount.closest('form'));

    await waitFor(() => expect(callsTo(app, 'POST', '/transactions').length).toBe(1));
    const body = JSON.parse(callsTo(app, 'POST', '/transactions')[0].options.body);
    expect(body).toMatchObject({
      kind: 'expense',
      account_id: 'acc_cash',
      amount_minor: 1250,
      category_id: 'cat_food',
      occurred_on: today(),
      payee: '楼下咖啡'
    });
    expect(await screen.findByText('已记入一笔')).toBeTruthy();
  });

  it('创建订阅：币种跟随支付账户并带首次扣费日', async () => {
    const app = await renderApp();

    await switchTab('订阅');
    fireEvent.click(await screen.findByRole('button', { name: '添加订阅' }));
    const anchor = await waitFor(() => {
      const el = document.querySelector('#sub-anchor');
      if (!el) throw new Error('subscription form is not rendered yet');
      return el;
    });

    fireEvent.input(document.querySelector('#sub-name'), { target: { value: 'iCloud+ 200GB' } });
    fireEvent.input(document.querySelector('#sub-amount'), { target: { value: '21' } });
    fireEvent.input(anchor, { target: { value: '2026-12-20' } });
    fireEvent.change(document.querySelector('#sub-cycle'), { target: { value: 'month' } });

    fireEvent.submit(anchor.closest('form'));

    await waitFor(() => expect(callsTo(app, 'POST', '/subscriptions').length).toBe(1));
    const body = JSON.parse(callsTo(app, 'POST', '/subscriptions')[0].options.body);
    expect(body).toMatchObject({
      name: 'iCloud+ 200GB',
      account_id: 'acc_cash',
      category_id: 'cat_subscription',
      currency_code: 'CNY',
      amount_minor: 2100,
      cycle_unit: 'month',
      cycle_interval: 1,
      anchor_date: '2026-12-20',
      auto_renew: true
    });
    expect(await screen.findByText('订阅已添加')).toBeTruthy();
  });

  it('导入预览：上传 CSV、展示预览行与导入状态', async () => {
    const app = await renderApp({
      'POST /imports/preview': {
        batch: {
          id: 'batch_1', filename: 'bill.csv', format: 'generic', encoding: 'UTF-8',
          row_total: 2, row_ok: 1, row_duplicate: 1, row_invalid: 0, status: 'preview'
        },
        rows: [
          {
            id: 'row_1', row_no: 1, occurred_on: '2026-12-01', kind: 'expense',
            amount_minor: 1234, currency_code: 'CNY', payee: '街角咖啡', note: '',
            status: 'ok'
          },
          {
            id: 'row_2', row_no: 2, occurred_on: '2026-12-02', kind: 'expense',
            amount_minor: 500, currency_code: 'CNY', payee: '便利店', note: '',
            status: 'duplicate'
          }
        ],
        headers: ['日期', '金额', '商家'],
        mapping: { occurred_on: '日期', amount: '金额', payee: '商家' }
      }
    });

    await switchTab('流水');
    fireEvent.click(await screen.findByRole('button', { name: '导入账单' }));

    const fileInput = await waitFor(() => {
      const el = document.querySelector('#import-file');
      if (!el) throw new Error('import panel is not rendered yet');
      return el;
    });
    const file = new File(['日期,金额,商家\n2026-12-01,12.34,街角咖啡\n'], 'bill.csv', {
      type: 'text/csv'
    });
    Object.defineProperty(fileInput, 'files', { value: [file], configurable: true });
    fireEvent.change(fileInput);

    fireEvent.submit(fileInput.closest('form'));

    await waitFor(() => expect(callsTo(app, 'POST', '/imports/preview').length).toBe(1));
    const upload = callsTo(app, 'POST', '/imports/preview')[0].options.body;
    expect(upload).toBeInstanceOf(FormData);
    expect(upload.get('format')).toBe('auto');
    expect(upload.get('account_id')).toBe('acc_cash');
    expect(upload.get('file').name).toBe('bill.csv');

    expect(await screen.findByText(/预览完成：可导入 1 行/)).toBeTruthy();
    expect(await screen.findByText('街角咖啡')).toBeTruthy();
    expect(screen.getByText('便利店')).toBeTruthy();
    expect(screen.getAllByText('可导入').length).toBeGreaterThan(0);
    expect(screen.getAllByText('重复').length).toBeGreaterThan(0);
  });

  it('报表页并行加载趋势、同比、订阅成本与现金流', async () => {
    const app = await renderApp({
      'GET /reports/categories/compare': {
        from: `${currentMonth()}-01`, to: `${currentMonth()}-31`,
        data: [{
          category_id: 'cat_food', name: '餐饮', current_minor: 3000,
          previous_minor: 1000, delta_minor: 2000, change_ratio: '2.0000', is_new: false
        }],
        meta: { previous_from: '2025-01-01', previous_to: '2025-01-31' }
      },
      'GET /reports/subscriptions/costs': {
        currency: 'CNY', total_annual_base_minor: 25200, monthly_equivalent_minor: 2100,
        items: [{
          id: 'sub_icloud', name: 'iCloud+ 200GB', currency_code: 'CNY',
          amount_minor: 2100, cycle_unit: 'month', cycle_interval: 1,
          annual_minor: 25200, annual_base_minor: 25200
        }]
      },
      'GET /reports/cashflow': {
        currency: 'CNY', baseline_income_minor: 0, baseline_other_minor: 0,
        assumption: '订阅 + 近 3 个月其他支出均值',
        points: [
          { month: '2026-07', phase: 'actual', income_minor: 100000, expense_minor: 30000, subscription_minor: 2100 },
          { month: '2027-01', phase: 'forecast', income_minor: 100000, expense_minor: 32000, subscription_minor: 2100 }
        ]
      },
      'GET /reports/trend': list([
        { bucket: currentMonth(), income_minor: 100000, expense_minor: 30000, net_minor: 70000 }
      ])
    });

    await switchTab('报表');

    await waitFor(() => {
      expect(callsTo(app, 'GET', '/reports/trend').length).toBe(1);
      expect(callsTo(app, 'GET', '/reports/categories/compare').length).toBe(1);
      expect(callsTo(app, 'GET', '/reports/subscriptions/costs').length).toBe(1);
      expect(callsTo(app, 'GET', '/reports/cashflow').length).toBe(1);
    });

    expect(await screen.findByText('餐饮')).toBeTruthy();
    expect(screen.getByText('iCloud+ 200GB')).toBeTruthy();
    expect(screen.getByText('现金流：实际与预测')).toBeTruthy();
    expect(screen.getAllByText('实际').length).toBeGreaterThan(0);
    expect(screen.getAllByText('预测').length).toBeGreaterThan(0);
    expect(screen.getAllByText(/252\.00/).length).toBeGreaterThan(0);
  });
});
