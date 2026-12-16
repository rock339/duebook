/* Minimal P0 web client: Vue 3 global build, native JS, no UI library. */
(function () {
  'use strict';

  const { createApp } = Vue;
  const API = '/api/v1';

  function isoToday() {
    const d = new Date();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return d.getFullYear() + '-' + m + '-' + day;
  }

  function monthOffset(offset) {
    const d = new Date();
    d.setDate(1);
    d.setMonth(d.getMonth() + offset);
    const m = String(d.getMonth() + 1).padStart(2, '0');
    return d.getFullYear() + '-' + m;
  }

  function addDays(date, days) {
    const d = new Date(date + 'T00:00:00');
    d.setDate(d.getDate() + days);
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return d.getFullYear() + '-' + m + '-' + day;
  }

  createApp({
    data() {
      return {
        token: localStorage.getItem('ledger_token') || '',
        tokenInput: localStorage.getItem('ledger_token') || '',
        theme: localStorage.getItem('ledger_theme') || 'light',
        tab: 'overview',
        tabs: [
          { id: 'overview', label: '概览' },
          { id: 'transactions', label: '流水' },
          { id: 'subscriptions', label: '订阅' },
          { id: 'reminders', label: '提醒' },
          { id: 'reports', label: '报表' },
          { id: 'accounts', label: '账户' },
          { id: 'profile', label: '我的' },
          { id: 'admin', label: '管理' }
        ],
        authChecked: false,
        authMode: 'login',
        authBusy: false,
        authError: '',
        authNotice: '',
        siteName: 'Duebook',
        setupState: { needs_setup: false, allow_registration: false, site_name: 'Duebook' },
        user: null,
        authForm: {
          email: '',
          password: '',
          display_name: '',
          ledger_name: '我的账本',
          base_currency: 'CNY',
          timezone: 'Asia/Shanghai',
          reset_token: '',
          new_password: ''
        },
        sessions: [],
        passwordForm: { current_password: '', new_password: '' },
        adminTab: 'users',
        adminUsers: [],
        adminUsersMeta: { page: 1, limit: 20, total: 0, has_more: false },
        adminUserQuery: '',
        adminCreate: { email: '', password: '', display_name: '', role: 'user' },
        adminSettings: {
          site_name: 'Duebook',
          allow_registration: false,
          session_ttl_days: 30,
          login_max_failures: 5,
          login_lockout_minutes: 15
        },
        adminAudit: [],
        adminAuditMeta: { page: 1, limit: 20, total: 0, has_more: false },
        adminAuditAction: '',
        adminNotice: '',
        ledger: {},
        accounts: [],
        categories: [],
        subscriptions: [],
        transactions: [],
        currencies: [],
        summary: [],
        categoryReport: [],
        forecast: {},
        upcoming: [],
        budgetUsage: [],
        notifications: [],
        unreadCount: 0,
        pendingFx: [],
        fxRates: [],
        fxBusy: false,
        backupPassphrase: '',
        backupConfirm: false,
        backupDoc: null,
        backupFileName: '',
        backupBusy: false,
        trend: [],
        categoryCompare: [],
        costs: { items: [] },
        cashflow: { points: [] },
        importPanel: false,
        importFormat: 'auto',
        importAccountId: '',
        importFile: null,
        importFileName: '',
        importBatch: null,
        importRows: [],
        importMapping: {},
        importHeaders: [],
        importBusy: false,
        mappingFields: [
          { key: 'occurred_on', label: '日期列' },
          { key: 'amount', label: '金额列' },
          { key: 'direction', label: '收支列' },
          { key: 'payee', label: '商家列' },
          { key: 'note', label: '备注列' },
          { key: 'external_id', label: '单号列' },
          { key: 'status', label: '状态列' },
          { key: 'category', label: '分类列' }
        ],
        error: '',
        notice: '',
        saving: false,
        txMonth: isoToday().slice(0, 7),
        transactionForm: null,
        subscriptionForm: null,
        accountForm: null
      };
    },

    computed: {
      baseCurrency() {
        return this.ledger.base_currency || 'CNY';
      },
      visibleTabs() {
        return this.tabs.filter((t) => t.id !== 'admin' || (this.user && this.user.role === 'admin'));
      },
      isAdmin() {
        return !!(this.user && this.user.role === 'admin');
      },
      monthLabel() {
        const m = isoToday().slice(0, 7);
        return m.slice(0, 4) + ' 年 ' + m.slice(5) + ' 月';
      },
      monthTotals() {
        const month = isoToday().slice(0, 7);
        const row = this.summary.find((b) => b.bucket === month);
        return {
          income: row ? row.income_minor : 0,
          expense: row ? row.expense_minor : 0,
          net: row ? row.net_minor : 0
        };
      },
      chart() {
        const buckets = [];
        for (let i = -5; i <= 0; i += 1) {
          buckets.push(monthOffset(i));
        }
        const byMonth = {};
        this.summary.forEach((b) => {
          byMonth[b.bucket] = b;
        });
        let max = 1;
        buckets.forEach((key) => {
          const row = byMonth[key] || { income_minor: 0, expense_minor: 0 };
          max = Math.max(max, row.income_minor, row.expense_minor);
        });
        return buckets.map((key) => {
          const row = byMonth[key] || { income_minor: 0, expense_minor: 0 };
          return {
            month: key,
            label: key.slice(5),
            expensePct: row.expense_minor > 0 ? Math.max(2, Math.round((row.expense_minor / max) * 100)) : 0,
            incomePct: row.income_minor > 0 ? Math.max(2, Math.round((row.income_minor / max) * 100)) : 0
          };
        });
      },
      composition() {
        const rows = this.categoryReport.slice(0, 4).map((c) => ({
          name: c.name,
          amount: c.amount_minor,
          pct: Number(c.ratio) * 100
        }));
        const rest = this.categoryReport.slice(4);
        if (rest.length) {
          const amount = rest.reduce((sum, c) => sum + c.amount_minor, 0);
          const ratio = rest.reduce((sum, c) => sum + Number(c.ratio), 0) * 100;
          rows.push({ name: '其他', amount, pct: ratio });
        }
        return rows.map((r) => Object.assign(r, { pctText: r.pct.toFixed(1) }));
      }
    },

    watch: {
      tab(value) {
        if (value === 'reports') {
          this.loadReports();
        }
        if (value === 'profile') {
          this.loadSessions();
        }
        if (value === 'admin') {
          this.loadAdmin();
        }
      }
    },

    mounted() {
      document.documentElement.dataset.theme = this.theme;
      this.bootstrap();
    },

    beforeUnmount() {
      if (this.notificationTimer) {
        window.clearInterval(this.notificationTimer);
      }
    },

    methods: {
      async api(path, options) {
        const opts = options || {};
        const isForm = typeof FormData !== 'undefined' && opts.body instanceof FormData;
        const headers = Object.assign({}, opts.headers || {});
        if (this.token) {
          headers.Authorization = 'Bearer ' + this.token;
        }
        if (!isForm) {
          headers['Content-Type'] = 'application/json';
        }
        const requestOptions = Object.assign({}, opts, { headers });
        delete requestOptions.skipAuthClear;
        const res = await fetch(API + path, requestOptions);
        if (res.status === 204) {
          return null;
        }
        const text = await res.text();
        let body = null;
        if (text) {
          try {
            body = JSON.parse(text);
          } catch (err) {
            body = null;
          }
        }
        if (res.status === 401 && !opts.skipAuthClear) {
          this.clearSession();
        }
        if (!res.ok) {
          const detail = body && (body.detail || body.code || body.title);
          throw new Error(detail || '请求失败 (' + res.status + ')');
        }
        return body;
      },

      async bootstrap() {
        try {
          const status = await this.api('/setup/status', { skipAuthClear: true });
          this.setupState = status;
          this.siteName = status.site_name || 'Duebook';
        } catch (err) {
          this.authError = '无法连接服务：' + err.message;
          this.authChecked = true;
          return;
        }
        if (this.setupState.needs_setup) {
          this.authMode = 'setup';
          this.authChecked = true;
          return;
        }
        if (this.token) {
          try {
            const me = await this.api('/auth/me', { skipAuthClear: true });
            this.user = me.user;
            this.authChecked = true;
            await this.loadAll();
            this.startPolling();
            return;
          } catch (err) {
            this.clearSession();
          }
        }
        this.authMode = 'login';
        this.authChecked = true;
      },

      startPolling() {
        if (this.notificationTimer) {
          window.clearInterval(this.notificationTimer);
        }
        if (!this.user) {
          return;
        }
        this.notificationTimer = window.setInterval(() => this.loadNotifications(), 60000);
      },

      clearSession() {
        if (this.notificationTimer) {
          window.clearInterval(this.notificationTimer);
          this.notificationTimer = null;
        }
        this.token = '';
        this.tokenInput = '';
        this.user = null;
        this.ledger = {};
        this.accounts = [];
        this.categories = [];
        this.subscriptions = [];
        this.transactions = [];
        this.currencies = [];
        this.summary = [];
        this.categoryReport = [];
        this.forecast = {};
        this.upcoming = [];
        this.budgetUsage = [];
        this.notifications = [];
        this.pendingFx = [];
        this.fxRates = [];
        this.sessions = [];
        this.adminUsers = [];
        this.adminAudit = [];
        this.transactionForm = null;
        this.subscriptionForm = null;
        this.accountForm = null;
        localStorage.removeItem('ledger_token');
        this.authMode = 'login';
        this.authChecked = true;
      },

      switchAuth(mode) {
        this.authMode = mode;
        this.authError = '';
        this.authNotice = '';
        this.authForm.password = '';
      },

      async afterAuth(result) {
        this.token = result.token;
        this.tokenInput = result.token;
        localStorage.setItem('ledger_token', this.token);
        this.user = result.user;
        this.authChecked = true;
        this.authError = '';
        this.authNotice = '';
        this.authForm.password = '';
        this.authForm.new_password = '';
        this.tab = 'overview';
        await this.loadAll();
        this.startPolling();
      },

      async submitLogin() {
        this.authBusy = true;
        this.authError = '';
        try {
          const result = await this.api('/auth/login', {
            method: 'POST',
            skipAuthClear: true,
            body: JSON.stringify({
              email: this.authForm.email,
              password: this.authForm.password
            })
          });
          await this.afterAuth(result);
        } catch (err) {
          this.authError = err.message;
        } finally {
          this.authBusy = false;
        }
      },

      async submitSetup() {
        this.authBusy = true;
        this.authError = '';
        try {
          const result = await this.api('/setup', {
            method: 'POST',
            skipAuthClear: true,
            body: JSON.stringify({
              email: this.authForm.email,
              password: this.authForm.password,
              display_name: this.authForm.display_name,
              ledger_name: this.authForm.ledger_name,
              base_currency: this.authForm.base_currency,
              timezone: this.authForm.timezone
            })
          });
          await this.afterAuth(result);
        } catch (err) {
          this.authError = err.message;
        } finally {
          this.authBusy = false;
        }
      },

      async submitRegister() {
        this.authBusy = true;
        this.authError = '';
        try {
          const result = await this.api('/auth/register', {
            method: 'POST',
            skipAuthClear: true,
            body: JSON.stringify({
              email: this.authForm.email,
              password: this.authForm.password,
              display_name: this.authForm.display_name
            })
          });
          await this.afterAuth(result);
        } catch (err) {
          this.authError = err.message;
        } finally {
          this.authBusy = false;
        }
      },

      async submitForgot() {
        this.authBusy = true;
        this.authError = '';
        this.authNotice = '';
        try {
          const result = await this.api('/auth/forgot', {
            method: 'POST',
            skipAuthClear: true,
            body: JSON.stringify({ email: this.authForm.email })
          });
          this.authNotice = result.message || '如果邮箱存在，重置令牌已生成';
          if (result.reset_token) {
            this.authForm.reset_token = result.reset_token;
            this.authNotice += ' 已填入重置令牌，请设置新密码。';
            this.authMode = 'reset';
          }
        } catch (err) {
          this.authError = err.message;
        } finally {
          this.authBusy = false;
        }
      },

      async submitReset() {
        this.authBusy = true;
        this.authError = '';
        try {
          await this.api('/auth/reset', {
            method: 'POST',
            skipAuthClear: true,
            body: JSON.stringify({
              token: this.authForm.reset_token,
              new_password: this.authForm.new_password
            })
          });
          this.authMode = 'login';
          this.authNotice = '密码已重置，请使用新密码登录。';
          this.authForm.password = '';
          this.authForm.new_password = '';
        } catch (err) {
          this.authError = err.message;
        } finally {
          this.authBusy = false;
        }
      },

      async saveToken() {
        this.token = this.tokenInput.trim();
        if (!this.token) {
          this.authError = '请输入令牌';
          return;
        }
        localStorage.setItem('ledger_token', this.token);
        await this.bootstrap();
      },

      async logout() {
        try {
          await this.api('/auth/logout', { method: 'POST', skipAuthClear: true, body: '{}' });
        } catch (err) {
          // Logging out locally is still correct when the session already expired.
        }
        this.clearSession();
        this.authNotice = '已退出登录';
      },

      async loadAll() {
        this.error = '';
        try {
          const results = await Promise.all([
            this.api('/ledger'),
            this.api('/accounts'),
            this.api('/categories'),
            this.api('/subscriptions'),
            this.api('/currencies')
          ]);
          this.ledger = results[0];
          this.accounts = results[1].data;
          this.categories = results[2].data;
          this.subscriptions = results[3].data;
          this.currencies = results[4].data;
          await Promise.all([
            this.loadTransactions(),
            this.loadOverview(),
            this.loadNotifications(),
            this.loadPendingFx(),
            this.loadFXRates()
          ]);
        } catch (err) {
          this.error = err.message;
        }
      },

      async loadSessions() {
        try {
          const body = await this.api('/auth/sessions');
          this.sessions = body.data || [];
        } catch (err) {
          this.error = err.message;
        }
      },

      async revokeSession(session) {
        try {
          await this.api('/auth/sessions/' + session.id, { method: 'DELETE' });
          if (session.current) {
            this.clearSession();
            this.authNotice = '当前会话已吊销，请重新登录';
            return;
          }
          this.notice = '会话已吊销';
          await this.loadSessions();
        } catch (err) {
          this.error = err.message;
        }
      },

      async changePassword() {
        if (!this.passwordForm.current_password || !this.passwordForm.new_password) {
          this.error = '请填写当前密码与新密码';
          return;
        }
        try {
          await this.api('/auth/password', {
            method: 'POST',
            body: JSON.stringify(this.passwordForm)
          });
          this.passwordForm = { current_password: '', new_password: '' };
          this.clearSession();
          this.authNotice = '密码已修改，所有会话已失效，请重新登录';
        } catch (err) {
          this.error = err.message;
        }
      },

      async loadAdmin() {
        if (!this.isAdmin) {
          return;
        }
        try {
          await Promise.all([
            this.loadAdminUsers(1),
            this.loadAdminAudit(1),
            this.loadAdminSettings()
          ]);
        } catch (err) {
          this.adminNotice = err.message;
        }
      },

      async loadAdminUsers(page) {
        try {
          const query = this.adminUserQuery ? '&q=' + encodeURIComponent(this.adminUserQuery) : '';
          const body = await this.api('/admin/users?page=' + page + '&limit=' + this.adminUsersMeta.limit + query);
          this.adminUsers = body.data;
          this.adminUsersMeta = body.meta;
        } catch (err) {
          this.adminNotice = err.message;
        }
      },

      async loadAdminAudit(page) {
        try {
          const action = this.adminAuditAction
            ? '&action=' + encodeURIComponent(this.adminAuditAction) : '';
          const body = await this.api('/admin/audit?page=' + page + '&limit=' + this.adminAuditMeta.limit + action);
          this.adminAudit = body.data;
          this.adminAuditMeta = body.meta;
        } catch (err) {
          this.adminNotice = err.message;
        }
      },

      async loadAdminSettings() {
        try {
          this.adminSettings = await this.api('/admin/settings');
        } catch (err) {
          this.adminNotice = err.message;
        }
      },

      async saveAdminSettings() {
        this.adminNotice = '';
        try {
          this.adminSettings = await this.api('/admin/settings', {
            method: 'PATCH',
            body: JSON.stringify({
              site_name: this.adminSettings.site_name,
              allow_registration: this.adminSettings.allow_registration,
              session_ttl_days: this.adminSettings.session_ttl_days,
              login_max_failures: this.adminSettings.login_max_failures,
              login_lockout_minutes: this.adminSettings.login_lockout_minutes
            })
          });
          this.siteName = this.adminSettings.site_name || this.siteName;
          this.adminNotice = '设置已保存';
          await this.loadAdminAudit(1);
        } catch (err) {
          this.adminNotice = err.message;
        }
      },

      async createAdminUser() {
        this.adminNotice = '';
        try {
          await this.api('/admin/users', {
            method: 'POST',
            body: JSON.stringify(this.adminCreate)
          });
          this.adminCreate = { email: '', password: '', display_name: '', role: 'user' };
          this.adminNotice = '用户已创建';
          await Promise.all([this.loadAdminUsers(1), this.loadAdminAudit(1)]);
        } catch (err) {
          this.adminNotice = err.message;
        }
      },

      async updateAdminUser(user, field, value) {
        this.adminNotice = '';
        try {
          await this.api('/admin/users/' + user.id, {
            method: 'PATCH',
            headers: { 'If-Match': '"' + user.version + '"' },
            body: JSON.stringify({ [field]: value })
          });
          this.adminNotice = '用户已更新';
          await Promise.all([this.loadAdminUsers(this.adminUsersMeta.page), this.loadAdminAudit(1)]);
        } catch (err) {
          this.adminNotice = err.message;
          await this.loadAdminUsers(this.adminUsersMeta.page);
        }
      },

      async deleteAdminUser(user) {
        if (!window.confirm('删除用户 ' + user.email + '？其数据将保留但无法登录。')) {
          return;
        }
        this.adminNotice = '';
        try {
          await this.api('/admin/users/' + user.id, {
            method: 'DELETE',
            headers: { 'If-Match': '"' + user.version + '"' }
          });
          this.adminNotice = '用户已删除';
          await Promise.all([this.loadAdminUsers(1), this.loadAdminAudit(1)]);
        } catch (err) {
          this.adminNotice = err.message;
        }
      },

      async resetAdminPassword(user) {
        if (!window.confirm('为用户 ' + user.email + ' 生成临时密码？其现有会话会全部失效。')) {
          return;
        }
        this.adminNotice = '';
        try {
          const result = await this.api('/admin/users/' + user.id + '/reset-password', {
            method: 'POST'
          });
          this.adminNotice = '临时密码：' + result.temporary_password;
          await this.loadAdminAudit(1);
        } catch (err) {
          this.adminNotice = err.message;
        }
      },

      async loadOverview() {
        const today = isoToday();
        try {
          const results = await Promise.all([
            this.api('/reports/summary?from=' + monthOffset(-5) + '-01&to=' + monthOffset(0) + '-31&granularity=month'),
            this.api('/reports/categories?from=' + monthOffset(0) + '-01&to=' + monthOffset(0) + '-31'),
            this.api('/reports/subscriptions/forecast?months=12'),
            this.api('/occurrences?from=' + today + '&to=' + addDays(today, 30)),
            this.api('/budgets/usage?month=' + monthOffset(0))
          ]);
          this.summary = results[0].data;
          this.categoryReport = results[1].data;
          this.forecast = results[2];
          this.upcoming = results[3].data.filter((o) =>
            o.status === 'planned' || o.status === 'pending_confirmation'
          ).slice(0, 6);
          this.budgetUsage = results[4].data;
        } catch (err) {
          this.error = err.message;
        }
      },

      async loadTransactions() {
        try {
          const body = await this.api(
            '/transactions?from=' + this.txMonth + '-01&to=' + this.txMonth + '-31&limit=50'
          );
          this.transactions = body.data;
        } catch (err) {
          this.error = err.message;
        }
      },

      exponent(currency) {
        const hit = this.currencies.find((c) => c.code === currency);
        return hit ? hit.exponent : 2;
      },

      money(minor, currency) {
        const exp = this.exponent(currency || this.baseCurrency);
        const v = (Number(minor) || 0) / Math.pow(10, exp);
        return v.toLocaleString('zh-CN', {
          minimumFractionDigits: exp,
          maximumFractionDigits: exp
        });
      },

      toMinor(value, currency) {
        const exp = this.exponent(currency || this.baseCurrency);
        return Math.round((Number(value) || 0) * Math.pow(10, exp));
      },

      accountName(id) {
        const hit = this.accounts.find((a) => a.id === id);
        return hit ? hit.name : '—';
      },

      accountCurrency(id) {
        const hit = this.accounts.find((a) => a.id === id);
        return hit ? hit.currency_code : this.baseCurrency;
      },

      formatTime(value) {
        if (!value) {
          return '';
        }
        const d = new Date(value);
        if (Number.isNaN(d.getTime())) {
          return value;
        }
        return d.toLocaleString('zh-CN', {
          year: 'numeric', month: '2-digit', day: '2-digit',
          hour: '2-digit', minute: '2-digit'
        });
      },

      categoryName(id) {
        if (!id) {
          return '未分类';
        }
        const hit = this.categories.find((c) => c.id === id);
        return hit ? hit.name : '未分类';
      },

      categoriesFor(kind) {
        return this.categories.filter((c) => c.kind === kind);
      },

      subscriptionName(id) {
        const hit = this.subscriptions.find((s) => s.id === id);
        return hit ? hit.name : '订阅扣费';
      },

      budgetLabel(usage) {
        return usage.scope === 'category' ? this.categoryName(usage.category_id) : '总预算';
      },

      cycleLabel(sub) {
        const unit = { day: '天', week: '周', month: '个月', year: '年' }[sub.cycle_unit] || '';
        if (sub.cycle_interval === 1) {
          return '每' + unit;
        }
        return '每 ' + sub.cycle_interval + ' ' + unit;
      },

      statusLabel(status) {
        return {
          active: '进行中',
          trial: '试用中',
          paused: '已暂停',
          canceled: '已取消',
          ended: '已结束',
          archived: '已归档'
        }[status] || status;
      },

      statusClass(status) {
        if (status === 'trial') {
          return 'tag-trial';
        }
        if (status === 'ended' || status === 'canceled' || status === 'archived') {
          return 'tag-ended';
        }
        if (status === 'active') {
          return 'tag-active';
        }
        return '';
      },

      txPositive(tx) {
        return tx.kind === 'income' || (tx.kind === 'transfer' && tx.transfer_direction === 'in');
      },

      txCategory(tx) {
        if (tx.kind !== 'transfer') {
          return this.categoryName(tx.category_id);
        }
        return tx.transfer_direction === 'in' ? '转账转入' : '转账转出';
      },

      txTitle(tx) {
        if (tx.kind === 'transfer') {
          return tx.note || '账户转账';
        }
        return tx.payee || tx.note || '—';
      },

      typeLabel(type) {
        return {
          cash: '现金',
          bank: '储蓄卡',
          credit_card: '信用卡',
          e_wallet: '电子钱包',
          prepaid: '预付卡',
          other: '其他'
        }[type] || type;
      },

      roleLabel(role) {
        return role === 'admin' ? '管理员' : '普通用户';
      },

      accountStatusLabel(status) {
        return {
          active: '正常',
          disabled: '已停用',
          deleted: '已删除'
        }[status] || status;
      },

      auditActionLabel(action) {
        return {
          'setup.completed': '初始化管理员',
          'auth.login': '登录',
          'auth.login_failed': '登录失败',
          'auth.logout': '退出',
          'auth.register': '注册',
          'auth.password_changed': '修改密码',
          'auth.password_reset_requested': '申请重置密码',
          'auth.password_reset': '重置密码',
          'auth.session_revoked': '吊销会话',
          'admin.user_created': '创建用户',
          'admin.user_updated': '更新用户',
          'admin.user_deleted': '删除用户',
          'admin.password_reset': '管理员重置密码',
          'admin.settings_updated': '修改系统设置'
        }[action] || action;
      },

      sessionAgent(session) {
        const ua = session.user_agent || '未知设备';
        return ua.length > 60 ? ua.slice(0, 60) + '…' : ua;
      },

      toggleTheme() {
        this.theme = this.theme === 'light' ? 'dark' : 'light';
        document.documentElement.dataset.theme = this.theme;
        localStorage.setItem('ledger_theme', this.theme);
      },

      openTransactionForm() {
        this.transactionForm = {
          kind: 'expense',
          amount: null,
          account_id: this.accounts.length ? this.accounts[0].id : '',
          category_id: '',
          occurred_on: isoToday(),
          payee: ''
        };
      },

      async saveTransaction() {
        if (!this.transactionForm) {
          return;
        }
        this.saving = true;
        try {
          const f = this.transactionForm;
          const currency = this.accountCurrency(f.account_id);
          await this.api('/transactions', {
            method: 'POST',
            body: JSON.stringify({
              kind: f.kind,
              account_id: f.account_id,
              amount_minor: this.toMinor(f.amount, currency),
              category_id: f.category_id || null,
              payee: f.payee || '',
              occurred_on: f.occurred_on
            })
          });
          this.transactionForm = null;
          this.notice = '已记入一笔';
          await Promise.all([
            this.loadTransactions(),
            this.loadOverview(),
            this.loadNotifications(),
            this.loadPendingFx(),
            this.loadFXRates()
          ]);
        } catch (err) {
          this.error = err.message;
        } finally {
          this.saving = false;
        }
      },

      async voidTransaction(tx) {
        try {
          await this.api('/transactions/' + tx.id + '/void', { method: 'POST' });
          this.notice = '已作废，记录保留';
          await Promise.all([
            this.loadTransactions(),
            this.loadOverview(),
            this.loadNotifications(),
            this.loadPendingFx(),
            this.loadFXRates()
          ]);
        } catch (err) {
          this.error = err.message;
        }
      },

      openSubscriptionForm() {
        const expense = this.categoriesFor('expense');
        const preferred = expense.find((c) => c.id === 'cat_subscription') || expense[0];
        this.subscriptionForm = {
          name: '',
          amount: null,
          account_id: this.accounts.length ? this.accounts[0].id : '',
          category_id: preferred ? preferred.id : '',
          cycle_unit: 'month',
          cycle_interval: 1,
          anchor_date: isoToday(),
          trial_end_date: ''
        };
      },

      async saveSubscription() {
        if (!this.subscriptionForm) {
          return;
        }
        this.saving = true;
        try {
          const f = this.subscriptionForm;
          const currency = this.accountCurrency(f.account_id);
          await this.api('/subscriptions', {
            method: 'POST',
            body: JSON.stringify({
              name: f.name,
              account_id: f.account_id,
              category_id: f.category_id,
              currency_code: currency,
              amount_minor: this.toMinor(f.amount, currency),
              cycle_unit: f.cycle_unit,
              cycle_interval: f.cycle_interval || 1,
              anchor_date: f.anchor_date,
              trial_end_date: f.trial_end_date || null,
              auto_renew: true
            })
          });
          this.subscriptionForm = null;
          this.notice = '订阅已添加';
          await this.reloadSubscriptions();
        } catch (err) {
          this.error = err.message;
        } finally {
          this.saving = false;
        }
      },

      async reloadSubscriptions() {
        const body = await this.api('/subscriptions');
        this.subscriptions = body.data;
        await this.loadOverview();
      },

      async postOccurrence(occ) {
        try {
          await this.api('/occurrences/' + occ.id + '/post', { method: 'POST', body: '{}' });
          this.notice = '已确认入账';
          await Promise.all([this.loadOverview(), this.loadTransactions()]);
        } catch (err) {
          this.error = err.message;
        }
      },

      async skipNext(sub) {
        if (!sub.next_due_date) {
          return;
        }
        try {
          await this.api('/subscriptions/' + sub.id + '/skip', {
            method: 'POST',
            body: JSON.stringify({ due_date: sub.next_due_date })
          });
          this.notice = '已跳过 ' + sub.next_due_date + ' 这一期';
          await this.reloadSubscriptions();
        } catch (err) {
          this.error = err.message;
        }
      },

      async cancelSubscription(sub) {
        const effective = window.prompt('取消生效日（此日之后的计划不再扣费）', sub.next_due_date || isoToday());
        if (!effective) {
          return;
        }
        try {
          await this.api('/subscriptions/' + sub.id + '/cancel', {
            method: 'POST',
            body: JSON.stringify({ effective_date: effective, reason: '用户取消' })
          });
          this.notice = '已记录取消，历史扣费保留';
          await this.reloadSubscriptions();
        } catch (err) {
          this.error = err.message;
        }
      },

      async loadNotifications() {
        try {
          const body = await this.api('/notifications?limit=50');
          this.notifications = body.data;
          this.unreadCount = (body.meta && body.meta.unread_count) || 0;
        } catch (err) {
          this.error = err.message;
        }
      },

      async markRead(note) {
        try {
          await this.api('/notifications/' + note.id + '/read', { method: 'POST' });
          await this.loadNotifications();
        } catch (err) {
          this.error = err.message;
        }
      },

      async markAllRead() {
        try {
          await this.api('/notifications/read-all', { method: 'POST' });
          await this.loadNotifications();
        } catch (err) {
          this.error = err.message;
        }
      },

      async loadPendingFx() {
        try {
          const body = await this.api('/transactions?fx_pending=1&limit=50');
          this.pendingFx = body.data;
        } catch (err) {
          this.error = err.message;
        }
      },

      async setTransactionFxRate(tx) {
        const answer = window.prompt(
          '1 ' + tx.currency_code + ' 等于多少 ' + this.baseCurrency + '？',
          '7.2'
        );
        if (!answer) {
          return;
        }
        try {
          await this.api('/transactions/' + tx.id + '/fx-rate', {
            method: 'POST',
            body: JSON.stringify({ rate: String(answer), fx_date: tx.occurred_on })
          });
          this.notice = '汇率已补录';
          await Promise.all([this.loadTransactions(), this.loadOverview(), this.loadPendingFx()]);
        } catch (err) {
          this.error = err.message;
        }
      },

      async loadFXRates() {
        try {
          const body = await this.api('/fx-rates/latest?base=' + this.baseCurrency);
          this.fxRates = body.rates;
        } catch (err) {
          this.error = err.message;
        }
      },

      async refreshFX() {
        this.fxBusy = true;
        try {
          const result = await this.api('/fx-rates/refresh', { method: 'POST', body: '{}' });
          this.notice = '汇率已更新：' + result.date + '，共 ' + result.count + ' 个币种';
          await this.loadFXRates();
        } catch (err) {
          this.error = '汇率拉取失败，已保留旧值：' + err.message;
        } finally {
          this.fxBusy = false;
        }
      },

      async exportBackup() {
        if (this.backupPassphrase && this.backupPassphrase.length < 8) {
          this.error = '备份口令至少 8 位，或留空导出明文备份';
          return;
        }
        this.backupBusy = true;
        try {
          const doc = await this.api('/backups/export', {
            method: 'POST',
            body: JSON.stringify({ passphrase: this.backupPassphrase })
          });
          const blob = new Blob([JSON.stringify(doc, null, 2)], { type: 'application/json' });
          const url = URL.createObjectURL(blob);
          const a = document.createElement('a');
          a.href = url;
          a.download = 'ledger-backup-' + isoToday() + '.json';
          a.click();
          URL.revokeObjectURL(url);
          this.notice = doc.encrypted ? '已导出加密备份' : '已导出明文备份';
        } catch (err) {
          this.error = err.message;
        } finally {
          this.backupBusy = false;
        }
      },

      async onBackupFile(event) {
        const file = event.target.files && event.target.files[0];
        if (!file) {
          this.backupDoc = null;
          this.backupFileName = '';
          return;
        }
        try {
          this.backupDoc = JSON.parse(await file.text());
          this.backupFileName = file.name;
          this.notice = '已选择备份文件：' + file.name;
        } catch (err) {
          this.backupDoc = null;
          this.backupFileName = '';
          this.error = '备份文件不是有效 JSON';
        }
      },

      async restoreBackup() {
        if (!this.backupDoc || !this.backupConfirm) {
          return;
        }
        if (!window.confirm('恢复会用备份覆盖当前账本数据，确定继续？')) {
          return;
        }
        this.backupBusy = true;
        try {
          const result = await this.api('/backups/restore', {
            method: 'POST',
            body: JSON.stringify({
              backup: this.backupDoc,
              passphrase: this.backupPassphrase,
              confirm: true
            })
          });
          this.notice = '恢复完成，共写入 ' + result.total + ' 行';
          this.backupConfirm = false;
          await this.loadAll();
        } catch (err) {
          this.error = '恢复失败：' + err.message;
        } finally {
          this.backupBusy = false;
        }
      },

      trendBars() {
        return this.trend.map((row) => {
          const max = Math.max(1, ...this.trend.map((r) => Math.max(r.income_minor, r.expense_minor)));
          return {
            month: row.bucket,
            label: row.bucket.slice(5),
            incomePct: row.income_minor > 0 ? Math.max(2, Math.round((row.income_minor / max) * 100)) : 0,
            expensePct: row.expense_minor > 0 ? Math.max(2, Math.round((row.expense_minor / max) * 100)) : 0
          };
        });
      },

      async loadReports() {
        try {
          const month = isoToday().slice(0, 7);
          const results = await Promise.all([
            this.api('/reports/trend?months=12'),
            this.api('/reports/categories/compare?from=' + month + '-01&to=' + month + '-31'),
            this.api('/reports/subscriptions/costs'),
            this.api('/reports/cashflow?months=12')
          ]);
          this.trend = results[0].data;
          this.categoryCompare = results[1].data;
          this.costs = results[2];
          this.cashflow = results[3];
        } catch (err) {
          this.error = err.message;
        }
      },

      openImport() {
        this.importPanel = true;
        this.importBatch = null;
        this.importRows = [];
        this.importMapping = {};
        this.importFile = null;
        this.importFileName = '';
        this.importHeaders = [];
        this.importFormat = 'auto';
        this.importAccountId = this.accounts.length ? this.accounts[0].id : '';
      },

      onImportFile(event) {
        const file = event.target.files && event.target.files[0];
        if (!file) {
          this.importFile = null;
          this.importFileName = '';
          return;
        }
        this.importFile = file;
        this.importFileName = file.name;
        this.importBatch = null;
        this.importRows = [];
        this.importHeaders = [];
        this.importMapping = {};
      },

      async previewImport(useMapping) {
        if (!this.importFile || !this.importAccountId) {
          this.error = '请选择账单文件与入账账户';
          return;
        }
        this.importBusy = true;
        try {
          const form = new FormData();
          form.append('file', this.importFile);
          form.append('format', this.importFormat);
          form.append('account_id', this.importAccountId);
          if (useMapping) {
            form.append('mapping', JSON.stringify(this.importMapping));
          }
          const body = await this.api('/imports/preview', { method: 'POST', body: form });
          this.importBatch = body.batch;
          this.importRows = body.rows.map((row) => Object.assign({}, row, {
            category_id: row.category_id || ''
          }));
          this.importHeaders = body.batch ? (body.headers || []) : [];
          this.importMapping = body.mapping || {};
          this.notice = '预览完成：可导入 ' + body.batch.row_ok + ' 行，重复 ' +
            body.batch.row_duplicate + ' 行，无效 ' + body.batch.row_invalid + ' 行';
        } catch (err) {
          this.error = '预览失败：' + err.message;
        } finally {
          this.importBusy = false;
        }
      },

      async updateImportRowCategory(row) {
        if (!this.importBatch) {
          return;
        }
        try {
          await this.api('/imports/' + this.importBatch.id + '/rows/' + row.id, {
            method: 'PATCH',
            body: JSON.stringify({ category_id: row.category_id || '' })
          });
        } catch (err) {
          this.error = '修改分类失败：' + err.message;
        }
      },

      async commitImport() {
        if (!this.importBatch) {
          return;
        }
        this.importBusy = true;
        try {
          const result = await this.api('/imports/' + this.importBatch.id + '/commit', {
            method: 'POST',
            body: JSON.stringify({ default_category_id: '' })
          });
          this.notice = '导入完成：新增 ' + result.imported + ' 笔，重复 ' +
            result.duplicates + ' 笔，无效 ' + result.failed + ' 笔';
          this.importBatch.status = 'committed';
          await Promise.all([this.loadTransactions(), this.loadOverview(), this.loadReports()]);
        } catch (err) {
          this.error = '导入失败：' + err.message;
        } finally {
          this.importBusy = false;
        }
      },

      importStatusLabel(status) {
        return { ok: '可导入', duplicate: '重复', invalid: '无效' }[status] || status;
      },

      importStatusClass(status) {
        if (status === 'ok') {
          return 'tag-active';
        }
        if (status === 'duplicate') {
          return 'tag-ended';
        }
        return 'tag-danger';
      },

      reportChange(value) {
        if (!value) {
          return '新增';
        }
        const n = Number(value) * 100;
        return (n > 0 ? '+' : '') + n.toFixed(1) + '%';
      },

      categoryNameById(id) {
        return this.categoryName(id);
      },

      openAccountForm() {
        this.accountForm = {
          name: '',
          type: 'cash',
          currency_code: this.baseCurrency,
          opening: 0
        };
      },

      async saveAccount() {
        if (!this.accountForm) {
          return;
        }
        this.saving = true;
        try {
          const f = this.accountForm;
          await this.api('/accounts', {
            method: 'POST',
            body: JSON.stringify({
              name: f.name,
              type: f.type,
              currency_code: f.currency_code,
              opening_balance_minor: this.toMinor(f.opening, f.currency_code)
            })
          });
          this.accountForm = null;
          this.notice = '账户已添加';
          const body = await this.api('/accounts');
          this.accounts = body.data;
          await this.loadOverview();
        } catch (err) {
          this.error = err.message;
        } finally {
          this.saving = false;
        }
      }
    }
  }).mount('#app');
})();
