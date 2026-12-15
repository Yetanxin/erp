/* ============================================================
   进销存 ERP —— 前端交互增强（原生 JS，无依赖）
   原则：只做体验增强，不改变任何表单字段名与后端约定；
        脚本不执行时页面仍可正常浏览与提交。
   ============================================================ */
(function () {
  'use strict';

  /* ---------- 通用小工具 ---------- */
  function toArray(list) { return Array.prototype.slice.call(list); }

  function parseNum(v) {
    var n = parseFloat(String(v == null ? '' : v).replace(/,/g, ''));
    return isFinite(n) ? n : 0;
  }

  function fmtMoney(n) {
    return Number(n || 0).toLocaleString('zh-CN', {
      minimumFractionDigits: 2,
      maximumFractionDigits: 2
    });
  }

  /* ---------- 1. 侧栏当前栏目高亮（最长匹配） ---------- */
  function markActiveNav() {
    var rawPath = location.pathname || '/';
    var path = rawPath.replace(/\/+$/, '') || '/';
    var best = null;
    var bestLen = -1;

    toArray(document.querySelectorAll('.nav-link')).forEach(function (a) {
      var href = (a.getAttribute('href') || '').replace(/\/+$/, '') || '/';
      var matched = path === href || path.indexOf(href + '/') === 0;
      if (matched && href.length > bestLen) {
        best = a;
        bestLen = href.length;
      }
    });
    if (best) best.classList.add('is-active');
  }

  /* ---------- 2. 移动端侧栏开关 ---------- */
  function setupMobileNav() {
    var toggle = document.querySelector('[data-nav-toggle]');
    var overlay = document.querySelector('[data-nav-overlay]');
    if (!toggle) return;

    function close() { document.body.classList.remove('nav-open'); }

    toggle.addEventListener('click', function () {
      var open = document.body.classList.toggle('nav-open');
      toggle.setAttribute('aria-expanded', open ? 'true' : 'false');
    });
    if (overlay) overlay.addEventListener('click', close);
    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape') close();
    });
  }

  /* ---------- 3. 表格搜索 + 状态筛选 ---------- */
  function setupFilters() {
    toArray(document.querySelectorAll('[data-filter-scope]')).forEach(function (scope) {
      var table = scope.querySelector('table[data-filter-table]');
      if (!table || !table.tBodies[0]) return;

      var rows = toArray(table.tBodies[0].rows);
      var input = scope.querySelector('[data-filter-input]');
      var countEl = scope.querySelector('[data-filter-count]');
      var emptyEl = scope.querySelector('[data-filter-empty]');
      var buttons = toArray(scope.querySelectorAll('[data-filter-status]'));
      var state = { q: '', status: '' };

      function rowText(row) {
        return (row.getAttribute('data-search') || row.textContent || '').toLowerCase();
      }
      function rowStatus(row) {
        return row.getAttribute('data-status') || '';
      }

      function apply() {
        var visible = 0;
        rows.forEach(function (row) {
          var okQ = !state.q || rowText(row).indexOf(state.q) !== -1;
          var okS = !state.status || rowStatus(row) === state.status;
          var show = okQ && okS;
          row.hidden = !show;
          if (show) visible++;
        });

        if (countEl) {
          countEl.textContent = (state.q || state.status)
            ? '显示 ' + visible + ' / ' + rows.length + ' 条'
            : '共 ' + rows.length + ' 条';
        }
        if (emptyEl) emptyEl.hidden = visible !== 0;

        buttons.forEach(function (btn) {
          var s = btn.getAttribute('data-filter-status') || '';
          btn.classList.toggle('is-active', s === state.status);
          var badge = btn.querySelector('[data-status-count]');
          if (badge) {
            var n = rows.filter(function (row) {
              return (!s || rowStatus(row) === s) && (!state.q || rowText(row).indexOf(state.q) !== -1);
            }).length;
            badge.textContent = n;
          }
        });
      }

      if (input) {
        input.addEventListener('input', function () {
          state.q = input.value.trim().toLowerCase();
          apply();
        });
      }
      buttons.forEach(function (btn) {
        btn.addEventListener('click', function () {
          state.status = btn.getAttribute('data-filter-status') || '';
          apply();
        });
      });

      apply();
    });
  }

  /* ---------- 4. 不可逆操作确认弹窗 ---------- */
  function setupConfirm() {
    var forms = toArray(document.querySelectorAll('form[data-confirm]'));
    if (!forms.length) return;

    var dlg = document.createElement('dialog');
    dlg.className = 'modal';
    dlg.innerHTML =
      '<form method="dialog" class="modal-card">' +
        '<div class="modal-icon"><svg class="icon" aria-hidden="true"><use href="#i-alert"></use></svg></div>' +
        '<h3 class="modal-title"></h3>' +
        '<p class="modal-desc"></p>' +
        '<div class="modal-actions">' +
          '<button type="button" class="btn btn-secondary" data-modal-cancel>取消</button>' +
          '<button type="submit" class="btn btn-primary" data-modal-confirm>确认</button>' +
        '</div>' +
      '</form>';
    document.body.appendChild(dlg);

    var titleEl = dlg.querySelector('.modal-title');
    var descEl = dlg.querySelector('.modal-desc');
    var okBtn = dlg.querySelector('[data-modal-confirm]');
    var cancelBtn = dlg.querySelector('[data-modal-cancel]');
    var innerForm = dlg.querySelector('form');
    var pending = null;

    function close() {
      pending = null;
      if (typeof dlg.close === 'function') dlg.close();
    }

    cancelBtn.addEventListener('click', close);
    dlg.addEventListener('click', function (e) {
      if (e.target === dlg) close();
    });

    innerForm.addEventListener('submit', function (e) {
      e.preventDefault();
      var f = pending;
      pending = null;
      if (typeof dlg.close === 'function') dlg.close();
      if (!f) return;
      f.dataset.confirmed = '1';
      if (typeof f.requestSubmit === 'function') f.requestSubmit();
      else f.submit();
    });

    forms.forEach(function (f) {
      f.addEventListener('submit', function (e) {
        if (f.dataset.confirmed === '1') {
          delete f.dataset.confirmed;
          return;
        }
        e.preventDefault();
        pending = f;
        titleEl.textContent = f.getAttribute('data-confirm-title') || '请确认操作';
        descEl.textContent = f.getAttribute('data-confirm') || '';
        okBtn.textContent = f.getAttribute('data-confirm-ok') || '确认';
        okBtn.className = 'btn ' + (f.getAttribute('data-confirm-danger') === '1' ? 'btn-danger' : 'btn-primary');

        if (typeof dlg.showModal === 'function') {
          dlg.showModal();
        } else if (window.confirm(descEl.textContent)) {
          f.dataset.confirmed = '1';
          f.requestSubmit();
        }
      });
    });
  }

  /* ---------- 5. 密码显示 / 隐藏 ---------- */
  function setupPasswordToggles() {
    toArray(document.querySelectorAll('[data-toggle-password]')).forEach(function (btn) {
      var wrap = btn.closest('.input-wrap');
      var input = wrap && wrap.querySelector('input');
      if (!input) return;

      btn.addEventListener('click', function () {
        var show = input.type === 'password';
        input.type = show ? 'text' : 'password';
        btn.textContent = show ? '隐藏' : '显示';
        btn.setAttribute('aria-pressed', show ? 'true' : 'false');
        input.focus();
      });
    });
  }

  /* ---------- 6. 演示账号一键填入 ---------- */
  function setupDemoFill() {
    toArray(document.querySelectorAll('[data-demo-user]')).forEach(function (btn) {
      btn.addEventListener('click', function () {
        var u = btn.getAttribute('data-demo-user') || '';
        var p = btn.getAttribute('data-demo-pass') || '';
        var uf = document.querySelector('input[name="username"]');
        var pf = document.querySelector('input[name="password"]');
        if (uf) uf.value = u;
        if (pf) pf.value = p;
        if (pf) pf.focus();
        else if (uf) uf.focus();
      });
    });
  }

  /* ---------- 7. 整行可点（管理端选人 / 选角色） ---------- */
  function setupClickableRows() {
    toArray(document.querySelectorAll('tr[data-href]')).forEach(function (tr) {
      function go(e) {
        if (e && e.target && e.target.closest && e.target.closest('a,button,input,select,label')) return;
        var href = tr.getAttribute('data-href');
        if (href) location.href = href;
      }
      tr.addEventListener('click', go);
      tr.addEventListener('keydown', function (e) {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          go();
        }
      });
      if (!tr.hasAttribute('tabindex')) tr.setAttribute('tabindex', '0');
    });
  }

  /* ---------- 8. 采购订单明细：增删行 / 自动带价 / 行金额与合计预览 ---------- */
  function setupPOForm() {
    var form = document.getElementById('po-form');
    if (!form) return;
    var tbody = form.querySelector('[data-po-rows]');
    if (!tbody) return;

    var rows = toArray(tbody.querySelectorAll('tr[data-po-row]'));
    if (!rows.length) return;

    var addBtn = form.querySelector('[data-add-row]');
    var totalEl = form.querySelector('[data-po-total]');

    function fieldVal(row, name) {
      var el = row.querySelector('[data-field="' + name + '"]');
      return el ? el.value.trim() : '';
    }
    function hasDataOrError(row) {
      if (row.querySelector('.err')) return true;
      return fieldVal(row, 'product') !== '' ||
             fieldVal(row, 'quantity') !== '' ||
             fieldVal(row, 'unit_price') !== '';
    }
    function ensureOneVisible() {
      var any = rows.some(function (r) { return !r.hidden; });
      if (!any) rows[0].hidden = false;
    }
    function updateAddBtn() {
      if (!addBtn) return;
      var hasHidden = rows.some(function (r) { return r.hidden; });
      addBtn.disabled = !hasHidden;
      addBtn.title = hasHidden ? '' : '已达明细行数上限';
    }
    function recalc() {
      var total = 0;
      rows.forEach(function (row) {
        var cell = row.querySelector('[data-line-amount]');
        var qtyRaw = fieldVal(row, 'quantity');
        var priceRaw = fieldVal(row, 'unit_price');
        if (row.hidden || qtyRaw === '' || priceRaw === '') {
          if (cell) cell.textContent = '—';
          return;
        }
        var q = parseNum(qtyRaw);
        var p = parseNum(priceRaw);
        if (q < 0 || p < 0) {
          if (cell) cell.textContent = '—';
          return;
        }
        var amount = q * p;
        total += amount;
        if (cell) cell.textContent = fmtMoney(amount);
      });
      if (totalEl) totalEl.textContent = fmtMoney(total);
    }

    rows.forEach(function (row) {
      var sel = row.querySelector('[data-field="product"]');
      var qty = row.querySelector('[data-field="quantity"]');
      var price = row.querySelector('[data-field="unit_price"]');
      var removeBtn = row.querySelector('[data-row-remove]');

      if (sel && price) {
        sel.addEventListener('change', function () {
          var opt = sel.options[sel.selectedIndex];
          var def = opt ? opt.getAttribute('data-price') : '';
          var emptyOrAuto = price.value.trim() === '' || price.dataset.auto === '1';
          if (def && emptyOrAuto) {
            price.value = def;
            price.dataset.auto = '1';
          }
          recalc();
        });
        price.addEventListener('input', function () {
          price.dataset.auto = '0';
          recalc();
        });
      }
      if (qty) qty.addEventListener('input', recalc);

      if (removeBtn) {
        removeBtn.addEventListener('click', function () {
          if (sel) sel.value = '';
          if (qty) qty.value = '';
          if (price) {
            price.value = '';
            delete price.dataset.auto;
          }
          var cell = row.querySelector('[data-line-amount]');
          if (cell) cell.textContent = '—';
          row.hidden = true;
          ensureOneVisible();
          updateAddBtn();
          recalc();
        });
      }
    });

    if (addBtn) {
      addBtn.addEventListener('click', function () {
        var next = rows.filter(function (r) { return r.hidden; })[0];
        if (!next) return;
        next.hidden = false;
        var sel = next.querySelector('[data-field="product"]');
        if (sel) sel.focus();
        updateAddBtn();
        recalc();
      });
    }

    // 初始：第一行必显示；其余有内容或带校验错误的行显示，空行折叠。
    rows.forEach(function (row, idx) {
      row.hidden = idx === 0 ? false : !hasDataOrError(row);
    });
    ensureOneVisible();
    updateAddBtn();
    recalc();
  }

  /* ---------- 9. 付款核销：实时合计 / 超额提示 / 自动分配 / 全额填入 ---------- */
  function setupWriteOffForm() {
    var form = document.getElementById('writeoff-form');
    if (!form) return;

    var unsettled = parseNum(form.getAttribute('data-unsettled'));
    var inputs = toArray(form.querySelectorAll('input[data-alloc]'));
    var totalEl = form.querySelector('[data-alloc-total]');
    var remainEl = form.querySelector('[data-alloc-remain]');
    var summaryEl = form.querySelector('[data-alloc-summary]');

    function recalc() {
      var total = 0;
      inputs.forEach(function (inp) {
        var val = parseNum(inp.value);
        total += val;
        var max = parseNum(inp.getAttribute('data-max'));
        inp.classList.toggle('is-over', val > max + 0.0001);
      });

      var remain = unsettled - total;
      var over = remain < -0.0001;
      if (summaryEl) summaryEl.classList.toggle('is-over', over);
      if (totalEl) totalEl.textContent = '¥ ' + fmtMoney(total);
      if (remainEl) {
        remainEl.textContent = (over ? '-¥ ' : '¥ ') + fmtMoney(Math.abs(remain));
      }
    }

    inputs.forEach(function (inp) {
      inp.addEventListener('input', recalc);
    });

    toArray(form.querySelectorAll('[data-fill-alloc]')).forEach(function (btn) {
      btn.addEventListener('click', function () {
        var wrap = btn.closest('.alloc-input');
        var inp = wrap && wrap.querySelector('input[data-alloc]');
        if (!inp) return;
        inp.value = inp.getAttribute('data-max') || '';
        recalc();
        inp.focus();
      });
    });

    var autoBtn = form.querySelector('[data-auto-alloc]');
    if (autoBtn) {
      autoBtn.addEventListener('click', function () {
        var remaining = unsettled;
        inputs.forEach(function (inp) {
          var max = parseNum(inp.getAttribute('data-max'));
          var alloc = Math.max(0, Math.min(max, remaining));
          // 金额列精度为 4 位小数：四舍五入后去掉末尾多余的 0，避免浮点误差尾巴
          inp.value = alloc > 0 ? String(parseFloat(alloc.toFixed(4))) : '';
          remaining -= alloc;
        });
        recalc();
      });
    }

    var clearBtn = form.querySelector('[data-clear-alloc]');
    if (clearBtn) {
      clearBtn.addEventListener('click', function () {
        inputs.forEach(function (inp) { inp.value = ''; });
        recalc();
      });
    }

    recalc();
  }

  /* ---------- 10. 角色权限勾选：分组全选 + 已选计数 ---------- */
  function setupPermForm() {
    var form = document.getElementById('perm-form');
    if (!form) return;

    var countEls = toArray(form.querySelectorAll('[data-perm-count]'));

    function items() {
      return toArray(form.querySelectorAll('input[name="permission_ids"]'));
    }

    function update() {
      var all = items();
      var checked = all.filter(function (b) { return b.checked; }).length;
      countEls.forEach(function (el) { el.textContent = checked + ' / ' + all.length; });

      toArray(form.querySelectorAll('[data-perm-group]')).forEach(function (group) {
        var master = group.querySelector('[data-perm-all]');
        if (!master) return;
        var boxes = toArray(group.querySelectorAll('input[name="permission_ids"]'));
        var n = boxes.filter(function (b) { return b.checked; }).length;
        master.checked = boxes.length > 0 && n === boxes.length;
        master.indeterminate = n > 0 && n < boxes.length;
      });
    }

    form.addEventListener('change', function (e) {
      var t = e.target;
      if (t.matches && t.matches('[data-perm-all]')) {
        var group = t.closest('[data-perm-group]');
        if (group) {
          toArray(group.querySelectorAll('input[name="permission_ids"]')).forEach(function (b) {
            b.checked = t.checked;
          });
        }
      }
      update();
    });

    update();
  }

  /* ---------- 11. 库存页低库存计数 ---------- */
  function setupInventoryStats() {
    var lowEls = toArray(document.querySelectorAll('[data-low-count]'));
    if (!lowEls.length) return;
    var low = 0;
    toArray(document.querySelectorAll('#balance-table tbody tr')).forEach(function (tr) {
      if (tr.getAttribute('data-low') === 'true') low++;
    });
    lowEls.forEach(function (el) { el.textContent = low; });
  }

  markActiveNav();
  setupMobileNav();
  setupFilters();
  setupConfirm();
  setupPasswordToggles();
  setupDemoFill();
  setupClickableRows();
  setupPOForm();
  setupWriteOffForm();
  setupPermForm();
  setupInventoryStats();
})();
