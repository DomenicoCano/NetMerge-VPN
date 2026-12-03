(() => {
  const $ = (id) => document.getElementById(id);
  const colors = ['#10b981', '#38bdf8', '#f59e0b', '#a855f7', '#ec4899'];
  const history = new Map();
  const maxPoints = 60;
  let lastState = null;
  let forceGuide = false;

  // Navigation tabs
  document.querySelectorAll('.nav-btn').forEach((btn) => {
    btn.addEventListener('click', () => {
      document.querySelectorAll('.nav-btn').forEach((b) => b.classList.remove('active'));
      document.querySelectorAll('.tab').forEach((t) => t.classList.remove('active'));
      btn.classList.add('active');
      $('tab-' + btn.dataset.tab).classList.add('active');
      if (btn.dataset.tab === 'bypass') loadProcesses();
    });
  });

  async function post(url, body) {
    const res = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body || {})
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok && data.error) alert(data.error);
    return data;
  }

  function fmt(v) {
    if (!v || v < 0.05) return '0.0';
    return v < 9.95 ? v.toFixed(1) : Math.round(v).toString();
  }

  function fmtBytes(b) {
    if (!b || b <= 0) return '0 МБ';
    const gb = b / (1024 * 1024 * 1024);
    if (gb >= 1) return gb.toFixed(2) + ' ГБ';
    return (b / (1024 * 1024)).toFixed(0) + ' МБ';
  }

  function stateLabel(st) {
    if (st === 'up') return 'Онлайн';
    if (st === 'no internet') return 'Нет интернета';
    if (st === 'checking') return 'Проверка...';
    return st || '—';
  }

  function kindIcon(k) {
    if (k === 'wifi') return '📶';
    if (k === 'phone') return '📱';
    if (k === 'ethernet') return '🔌';
    return '🌐';
  }

  function render(s) {
    lastState = s;
    $('appVersion').textContent = s.version || 'v1.0.0';
    $('brandDot').classList.toggle('on', s.merging);
    const badge = $('mergeBadge');
    badge.classList.toggle('on', s.merging);
    if (s.merging) {
      $('mergeStatusText').textContent = 'Суммирование активно';
    } else if (s.auto_paused) {
      $('mergeStatusText').textContent = 'Пауза: только 1 интернет-канал';
    } else {
      $('mergeStatusText').textContent = 'На паузе';
    }

    const toggleBtn = $('btnToggle');
    toggleBtn.textContent = s.merging ? 'Приостановить' : 'Включить';
    toggleBtn.classList.toggle('paused', s.merging);

    $('totalDown').textContent = fmt(s.total_down_mbps);
    $('totalUp').textContent = fmt(s.total_up_mbps);

    const errBanner = $('errorBanner');
    if (s.last_error) {
      errBanner.textContent = 'Ошибка: ' + s.last_error;
      errBanner.classList.remove('hidden');
    } else {
      errBanner.classList.add('hidden');
    }

    const conflictBanner = $('conflictBanner');
    if (s.vpn && s.vpn.conflict_warning) {
      conflictBanner.textContent = '⚠️ ' + s.vpn.conflict_warning;
      conflictBanner.classList.remove('hidden');
    } else {
      conflictBanner.classList.add('hidden');
    }

    // VPN Status
    const vpnPill = $('vpnStatePill');
    const sidePill = $('sidebarVpnPill');
    if (s.vpn && s.vpn.detected && s.vpn.socks_verified) {
      vpnPill.textContent = 'Подключён';
      vpnPill.className = 'pill ok';
      sidePill.textContent = 'VPN: ' + (s.vpn.app_name || 'Happ') + ' ✓';
      sidePill.className = 'mini-status ok';
    } else if (s.vpn && s.vpn.detected) {
      vpnPill.textContent = 'Найден процесс';
      vpnPill.className = 'pill warn';
      sidePill.textContent = 'VPN: ожидание SOCKS5';
      sidePill.className = 'mini-status warn';
    } else {
      vpnPill.textContent = 'Не найден';
      vpnPill.className = 'pill';
      sidePill.textContent = s.vpn_mode === 'direct' ? 'Режим без VPN' : 'VPN не запущен';
      sidePill.className = 'mini-status';
    }

    $('vpnAppName').textContent = (s.vpn && s.vpn.app_name) ? s.vpn.app_name : 'Не обнаружен';
    $('vpnSocksLabel').textContent = (s.vpn && s.vpn.socks_addr) ? s.vpn.socks_addr : '—';

    const vt = s.vpn_traffic || {};
    $('vpnTrafficStats').textContent = `↓${fmt((vt.vpn_rate_in || 0) * 8 / 1e6)} ↑${fmt((vt.vpn_rate_out || 0) * 8 / 1e6)} Мбит/с`;
    $('directTrafficStats').textContent = `↓${fmt((vt.direct_rate_in || 0) * 8 / 1e6)} ↑${fmt((vt.direct_rate_out || 0) * 8 / 1e6)} Мбит/с`;

    if (document.activeElement !== $('vpnModeSelect')) $('vpnModeSelect').value = s.vpn_mode || 'vpn_protected';
    if (document.activeElement !== $('vpnSocksInput') && !$('vpnSocksInput').dataset.dirty) {
      $('vpnSocksInput').value = s.vpn_socks_addr || '';
    }
    $('chkKillSwitch').checked = !!s.kill_switch;

    // Strategy pills
    const curStrat = s.strategy || 'smart';
    document.querySelectorAll('.strat-btn').forEach((b) => {
      b.classList.toggle('active', b.dataset.strategy === curStrat);
    });

    // Overview Adapters
    const adapters = s.adapters || [];
    const onlineCount = adapters.filter((a) => a.enabled && (a.state === 'up' || a.state6 === 'up')).length;
    const enabledCount = adapters.filter((a) => a.enabled).length;
    const guideCard = $('onboardingCard');
    const guideSteps = $('guideSteps');
    const btnGuide = $('btnToggleGuide');
    if (onlineCount >= 2) {
      guideCard.classList.add('ready');
      $('guideTitle').textContent = `✓ Объединение ${onlineCount} интернет-каналов готово к работе`;
      $('guideSub').textContent = s.merging
        ? 'Нагрузка автоматически распределяется между всеми активными сетями.'
        : 'Нажмите кнопку «Включить» вверху справа, чтобы начать суммирование скорости.';
      btnGuide.classList.remove('hidden');
      btnGuide.textContent = forceGuide ? 'Скрыть памятку' : 'Показать памятку';
      guideSteps.classList.toggle('hidden', !forceGuide);
    } else {
      guideCard.classList.remove('ready');
      $('guideTitle').textContent = enabledCount <= 1
        ? 'Как объединить интернет-каналы (сейчас подключена 1 сеть)'
        : 'Как объединить интернет-каналы (ожидается интернет на 2-й сети)';
      $('guideSub').textContent = 'Чтобы ускорить интернет и VPN, подключите второй канал (например, телефон по USB-модему):';
      btnGuide.classList.add('hidden');
      guideSteps.classList.remove('hidden');
    }
    $('overviewAdapters').innerHTML = adapters.map((a) => `
      <div class="adapter-card ${a.enabled ? '' : 'disabled'}">
        <div class="adapter-top">
          <div class="adapter-name">${kindIcon(a.kind)} ${esc(a.alias || a.name)}</div>
          <div class="inline-row" style="gap:6px;align-items:center">
            ${a.ping_ms > 0 ? `<span class="ping-badge">${Math.round(a.ping_ms)} мс</span>` : ''}
            <span class="pill ${a.cap_reached ? 'warn' : (a.state === 'up' || a.state6 === 'up' ? 'ok' : 'warn')}">${
              a.cap_reached ? 'Лимит ГБ' : (a.enabled ? stateLabel(a.state) : 'Отключён')
            }</span>
          </div>
        </div>
        <div class="adapter-sub">${esc(a.isp || a.name)} ${a.ip ? '· ' + esc(a.ip) : ''} · Сессия: ${fmtBytes(a.total_bytes)}${a.data_cap_gb > 0 ? ' / ' + a.data_cap_gb + ' ГБ' : ''}</div>
        <div class="adapter-metrics">
          <span class="accent-green">↓ ${fmt(a.down_mbps)} Мбит/с</span>
          <span class="accent-cyan">↑ ${fmt(a.up_mbps)} Мбит/с</span>
          <span>Вес: ${a.weight_pct}%</span>
        </div>
      </div>
    `).join('') || '<div class="card-desc">Активные сетевые адаптеры не найдены.</div>';

    // Speedtest UI
    const st = s.speed_test || {};
    const stBtn = $('btnSpeedTest');
    stBtn.textContent = st.running ? 'Остановить' : 'Запустить тест';
    stBtn.classList.toggle('paused', !!st.running);
    if (st.running || st.completed) {
      $('speedtestBody').classList.remove('hidden');
      $('stProgress').style.width = (st.progress_pct || 0) + '%';
      $('stCurrent').textContent = fmt(st.current_mbps);
      $('stAvg').textContent = fmt(st.avg_mbps);
      $('stPeak').textContent = fmt(st.peak_mbps);
      $('stMB').textContent = (st.total_mb || 0).toFixed(1);
      const am = st.adapter_mbps || {};
      $('stBreakdown').innerHTML = Object.keys(am).map((k) =>
        `<span class="chip">${esc(k)}: <b>${fmt(am[k])} Мбит/с</b></span>`
      ).join('');
      const stErr = $('stError');
      if (st.error) {
        stErr.textContent = st.error;
        stErr.classList.remove('hidden');
      } else {
        stErr.classList.add('hidden');
      }
    }

    // Full Adapters tab (only rebuild when user isn't typing in an alias input)
    if (!document.activeElement || !document.activeElement.closest('#adaptersFullList')) {
      $('adaptersFullList').innerHTML = adapters.map((a) => `
        <div class="adapter-full-row">
          <div>
            <div class="adapter-name">${kindIcon(a.kind)} ${esc(a.alias || a.name)} ${a.ping_ms > 0 ? `<span class="ping-badge">${Math.round(a.ping_ms)} мс</span>` : ''}</div>
            <div class="adapter-sub">${esc(a.name)} ${a.isp ? '· ' + esc(a.isp) : ''} ${a.ip ? '· ' + esc(a.ip) : ''}</div>
          </div>
          <div>
            <div>↓ <b>${fmt(a.down_mbps)}</b> / ↑ <b>${fmt(a.up_mbps)}</b> Мбит/с</div>
            <div class="adapter-sub">Потоков: ${a.active} · Доля: ${a.weight_pct}% · ${fmtBytes(a.total_bytes)}${a.cool_mbps > 0 ? ' · Охлажд. ' + a.cool_mbps : ''}</div>
          </div>
          <div class="adapter-controls">
            <select class="limit-sel" data-name="${esc(a.name)}" title="Ограничение скорости">
              ${[0, 5, 10, 20, 50, 100, 200].map((v) =>
                `<option value="${v}" ${Math.abs(a.limit_mbps - v) < 0.01 ? 'selected' : ''}>${v === 0 ? 'Без лим. Мбит' : v + ' Мбит/с'}</option>`
              ).join('')}
            </select>
            <select class="cap-sel" data-name="${esc(a.name)}" title="Лимит трафика на сессию (ГБ)">
              ${[0, 1, 3, 5, 10, 20, 50].map((v) =>
                `<option value="${v}" ${Math.abs((a.data_cap_gb || 0) - v) < 0.01 ? 'selected' : ''}>${v === 0 ? 'Без лим. ГБ' : v + ' ГБ'}</option>`
              ).join('')}
            </select>
            <input type="text" class="alias-inp" data-name="${esc(a.name)}" value="${esc(a.alias || '')}" placeholder="Псевдоним">
            <label title="Считать этот адаптер модемом телефона"><input type="checkbox" class="phone-chk" data-name="${esc(a.name)}" ${a.phone ? 'checked' : ''}> 📱</label>
          </div>
          <label class="switch">
            <input type="checkbox" class="enable-chk" data-name="${esc(a.name)}" ${a.enabled ? 'checked' : ''}>
            <span class="slider"></span>
          </label>
        </div>
      `).join('');

      document.querySelectorAll('.enable-chk').forEach((el) => el.addEventListener('change', (e) => {
        post('/api/adapter', { name: e.target.dataset.name, action: e.target.checked ? 'enable' : 'disable' });
      }));
      document.querySelectorAll('.limit-sel').forEach((el) => el.addEventListener('change', (e) => {
        post('/api/adapter', { name: e.target.dataset.name, action: 'limit', limit_mbps: Number(e.target.value) });
      }));
      document.querySelectorAll('.cap-sel').forEach((el) => el.addEventListener('change', (e) => {
        post('/api/adapter', { name: e.target.dataset.name, action: 'datacap', data_cap_gb: Number(e.target.value) });
      }));
      document.querySelectorAll('.phone-chk').forEach((el) => el.addEventListener('change', (e) => {
        post('/api/adapter', { name: e.target.dataset.name, action: 'phone', phone: e.target.checked });
      }));
      document.querySelectorAll('.alias-inp').forEach((el) => el.addEventListener('change', (e) => {
        post('/api/adapter', { name: e.target.dataset.name, action: 'alias', alias: e.target.value.trim() });
      }));
    }

    // Bypass list
    $('bypassList').innerHTML = (s.bypass_list || []).map((exe) => `
      <span class="chip">${esc(exe)} <button data-exe="${esc(exe)}" title="Удалить">×</button></span>
    `).join('') || '<div class="card-desc">Список исключений пуст — весь трафик идёт через VPN.</div>';
    document.querySelectorAll('#bypassList button').forEach((b) => b.addEventListener('click', () => {
      post('/api/bypass', { action: 'remove', exe: b.dataset.exe });
    }));

    // Settings checkboxes
    $('setAutostart').checked = !!s.autostart;
    $('setGameMode').checked = !!s.game_mode;
    $('setAutoPause').checked = !!s.auto_pause;
    $('setPhoneCooling').checked = !!s.phone_cooling;
    $('setShowSpeed').checked = !!s.show_speed;
    $('setLookupISP').checked = !!s.lookup_isp;
    if (document.activeElement !== $('setV6Mode')) $('setV6Mode').value = s.v6_mode || 'auto';

    // Logs
    if (s.logs) {
      const box = $('logBox');
      const atBottom = box.scrollHeight - box.scrollTop - box.clientHeight < 40;
      box.textContent = s.logs.join('\n');
      if (atBottom) box.scrollTop = box.scrollHeight;
    }

    // Chart history
    for (const a of adapters) {
      if (!a.enabled) continue;
      let arr = history.get(a.name);
      if (!arr) { arr = new Array(maxPoints).fill(0); history.set(a.name, arr); }
      arr.push(a.down_mbps + a.up_mbps);
      if (arr.length > maxPoints) arr.shift();
    }
    drawChart(adapters.filter((a) => a.enabled));
  }

  function drawChart(activeAdapters) {
    const canvas = $('speedChart');
    const rect = canvas.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    const dpr = window.devicePixelRatio || 1;
    canvas.width = Math.floor(rect.width * dpr);
    canvas.height = Math.floor(rect.height * dpr);
    const ctx = canvas.getContext('2d');
    ctx.scale(dpr, dpr);

    const w = rect.width, h = rect.height;
    const padL = 42, padR = 12, padT = 10, padB = 20;
    const cw = w - padL - padR, ch = h - padT - padB;

    let maxVal = 10;
    activeAdapters.forEach((a) => {
      for (const v of (history.get(a.name) || [])) {
        if (v > maxVal) maxVal = v;
      }
    });
    maxVal = Math.ceil(maxVal / 10) * 10;

    ctx.clearRect(0, 0, w, h);
    ctx.strokeStyle = 'rgba(255,255,255,0.06)';
    ctx.fillStyle = '#8b9bb4';
    ctx.font = '11px Segoe UI';
    for (let i = 0; i <= 4; i++) {
      const y = padT + (ch * i) / 4;
      ctx.beginPath(); ctx.moveTo(padL, y); ctx.lineTo(w - padR, y); ctx.stroke();
      const label = Math.round(maxVal * (1 - i / 4));
      ctx.fillText(label + '', 4, y + 4);
    }

    $('chartLegend').innerHTML = activeAdapters.map((a, idx) =>
      `<span class="legend-item"><span class="legend-dot" style="background:${colors[idx % colors.length]}"></span>${esc(a.alias || a.name)}</span>`
    ).join('');

    activeAdapters.forEach((a, idx) => {
      const arr = history.get(a.name) || [];
      if (arr.length < 2) return;
      const color = colors[idx % colors.length];
      ctx.beginPath();
      arr.forEach((v, i) => {
        const x = padL + (i / (maxPoints - 1)) * cw;
        const y = padT + ch - Math.min(1, v / maxVal) * ch;
        if (i === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
      });
      ctx.strokeStyle = color;
      ctx.lineWidth = 2;
      ctx.stroke();
    });
  }

  async function loadProcesses() {
    const res = await fetch('/api/processes');
    if (!res.ok) return;
    const procs = await res.json();
    $('runningProcs').innerHTML = (procs || []).map((p) => `
      <div class="proc-row">
        <span class="mono">${esc(p.exe)}</span>
        <button data-exe="${esc(p.exe)}">+ Исключить</button>
      </div>
    `).join('');
    document.querySelectorAll('#runningProcs button').forEach((b) => b.addEventListener('click', () => {
      post('/api/bypass', { action: 'add', exe: b.dataset.exe });
    }));
  }

  function esc(str) {
    return String(str || '').replace(/[&<>"']/g, (c) => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  }

  // Event wiring
  document.querySelectorAll('.strat-btn').forEach((b) => b.addEventListener('click', () => {
    post('/api/settings', { key: 'strategy', str_val: b.dataset.strategy });
  }));
  $('btnSpeedTest').addEventListener('click', () => {
    const running = !!(lastState && lastState.speed_test && lastState.speed_test.running);
    post('/api/speedtest', { action: running ? 'stop' : 'start', mode: $('speedtestMode').value });
  });
  $('btnToggleGuide').addEventListener('click', () => {
    forceGuide = !forceGuide;
    if (lastState) render(lastState);
  });
  $('btnToggle').addEventListener('click', () => post('/api/toggle', { on: !(lastState && lastState.merging) }));
  $('vpnSocksInput').addEventListener('input', () => { $('vpnSocksInput').dataset.dirty = '1'; });
  $('btnSaveVpn').addEventListener('click', () => {
    delete $('vpnSocksInput').dataset.dirty;
    post('/api/vpn', {
      mode: $('vpnModeSelect').value,
      socks_addr: $('vpnSocksInput').value.trim(),
      kill_switch: $('chkKillSwitch').checked
    });
  });
  $('vpnModeSelect').addEventListener('change', () => $('btnSaveVpn').click());
  $('chkKillSwitch').addEventListener('change', () => $('btnSaveVpn').click());

  $('btnAddBypass').addEventListener('click', () => {
    const val = $('bypassInput').value.trim();
    if (!val) return;
    $('bypassInput').value = '';
    post('/api/bypass', { action: 'add', exe: val });
  });
  document.querySelectorAll('[data-preset]').forEach((b) => b.addEventListener('click', () => {
    post('/api/bypass', { action: 'preset', preset: b.dataset.preset });
  }));
  $('btnRefreshProcs').addEventListener('click', loadProcesses);

  const wireBool = (id, key) => $(id).addEventListener('change', (e) => {
    post('/api/settings', { key, bool_val: e.target.checked });
  });
  wireBool('setAutostart', 'autostart');
  wireBool('setGameMode', 'game_mode');
  wireBool('setAutoPause', 'auto_pause');
  wireBool('setPhoneCooling', 'phone_cooling');
  wireBool('setShowSpeed', 'show_speed');
  wireBool('setLookupISP', 'lookup_isp');
  $('setV6Mode').addEventListener('change', (e) => post('/api/settings', { key: 'v6_mode', str_val: e.target.value }));
  $('btnCleanup').addEventListener('click', async () => {
    await post('/api/cleanup');
    alert('Аварийная очистка маршрутов выполнена.');
  });
  $('btnQuit').addEventListener('click', async () => {
    await post('/api/quit');
    window.close();
  });

  // Connect live SSE stream
  function connectSSE() {
    const es = new EventSource('/api/events');
    es.onmessage = (ev) => {
      try { render(JSON.parse(ev.data)); } catch (_) {}
    };
    es.onerror = () => {
      es.close();
      setTimeout(connectSSE, 1500);
    };
  }
  connectSSE();
})();
