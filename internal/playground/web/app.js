(function () {
  'use strict';

  // Elements
  const sourceInput = document.getElementById('source-input');
  const sourceGutter = document.getElementById('source-gutter');
  const schemaInput = document.getElementById('schema-input');
  const schemaGutter = document.getElementById('schema-gutter');
  const sampleSelect = document.getElementById('sample-select');
  const btnRun = document.getElementById('btn-run');
  const statusPill = document.getElementById('status-pill');
  const statusText = document.getElementById('status-text');
  const themeToggle = document.getElementById('theme-toggle');
  const themeIcon = document.getElementById('theme-icon');
  const schemaEnableToggle = document.getElementById('schema-enable-toggle');
  const btnFormatSchema = document.getElementById('btn-format-schema');
  const optMode = document.getElementById('opt-mode');
  const optLive = document.getElementById('opt-live-validation');
  const optRich = document.getElementById('opt-rich');
  const optTrailing = document.getElementById('opt-trailing-delimiter');
  const sourceMeta = document.getElementById('source-meta');
  const execTime = document.getElementById('exec-time');
  const diagCount = document.getElementById('diag-count');

  const paneAeos = document.getElementById('aeos-result');
  const paneBindings = document.getElementById('bindings-result');
  const paneDiagnostics = document.getElementById('diagnostics-result');
  const paneTokens = document.getElementById('tokens-result');

  let samples = [];
  let debounceTimer = null;

  // Initialize
  function init() {
    setupTabs();
    setupGutters();
    setupTheme();
    loadSamples();

    btnRun.addEventListener('click', runProcessing);
    btnFormatSchema.addEventListener('click', formatSchemaJSON);

    sourceInput.addEventListener('input', () => {
      updateGutter(sourceInput, sourceGutter);
      updateLineCount(sourceInput, sourceMeta);
      triggerLiveRun();
    });

    schemaInput.addEventListener('input', () => {
      updateGutter(schemaInput, schemaGutter);
      triggerLiveRun();
    });

    sampleSelect.addEventListener('change', onSampleChange);
    optMode.addEventListener('change', triggerLiveRun);
    schemaEnableToggle.addEventListener('change', triggerLiveRun);
    optRich.addEventListener('change', triggerLiveRun);
    optTrailing.addEventListener('change', triggerLiveRun);

    // Keyboard shortcut Cmd+Enter or Ctrl+Enter to run
    window.addEventListener('keydown', (e) => {
      if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
        e.preventDefault();
        runProcessing();
      }
    });

    // Initial update
    updateGutter(sourceInput, sourceGutter);
    updateGutter(schemaInput, schemaGutter);
  }

  // Tabs Handling
  function setupTabs() {
    document.querySelectorAll('.panel').forEach((panel) => {
      const tabs = panel.querySelectorAll('.tab');
      tabs.forEach((tab) => {
        tab.addEventListener('click', () => {
          tabs.forEach((t) => t.classList.remove('is-active'));
          tab.classList.add('is-active');

          const targetId = tab.getAttribute('data-target');
          panel.querySelectorAll('.tab-pane').forEach((pane) => {
            pane.classList.remove('is-active');
          });
          const targetPane = document.getElementById(targetId);
          if (targetPane) {
            targetPane.classList.add('is-active');
          }
        });
      });
    });
  }

  // Gutter & Editor Line Numbers
  function setupGutters() {
    const bindScroll = (input, gutter) => {
      input.addEventListener('scroll', () => {
        gutter.scrollTop = input.scrollTop;
      });

      // Handle Tab key
      input.addEventListener('keydown', (e) => {
        if (e.key === 'Tab') {
          e.preventDefault();
          const start = input.selectionStart;
          const end = input.selectionEnd;
          input.value = input.value.substring(0, start) + '  ' + input.value.substring(end);
          input.selectionStart = input.selectionEnd = start + 2;
          updateGutter(input, gutter);
          triggerLiveRun();
        }
      });
    };

    bindScroll(sourceInput, sourceGutter);
    bindScroll(schemaInput, schemaGutter);
  }

  function updateGutter(input, gutter) {
    const lines = input.value.split('\n').length;
    let numbers = '';
    for (let i = 1; i <= lines; i++) {
      numbers += i + '\n';
    }
    gutter.textContent = numbers;
  }

  function updateLineCount(input, label) {
    const lines = input.value.split('\n').length;
    label.textContent = `${lines} ${lines === 1 ? 'line' : 'lines'}`;
  }

  // Theme Management
  function setupTheme() {
    const saved = localStorage.getItem('aeon_playground_theme') || 'dark';
    setTheme(saved);

    themeToggle.addEventListener('click', () => {
      const current = document.body.classList.contains('theme-light') ? 'light' : 'dark';
      const next = current === 'dark' ? 'light' : 'dark';
      setTheme(next);
      localStorage.setItem('aeon_playground_theme', next);
    });
  }

  function setTheme(theme) {
    if (theme === 'light') {
      document.body.classList.remove('theme-dark');
      document.body.classList.add('theme-light');
      themeIcon.textContent = '🌙';
    } else {
      document.body.classList.remove('theme-light');
      document.body.classList.add('theme-dark');
      themeIcon.textContent = '☀️';
    }
  }

  // Load Sample Fixtures from API
  async function loadSamples() {
    try {
      const res = await fetch('/api/samples');
      if (!res.ok) return;
      samples = await res.json();
      sampleSelect.innerHTML = '<option value="" disabled selected>Load a sample fixture...</option>';
      samples.forEach((sample, idx) => {
        const opt = document.createElement('option');
        opt.value = sample.id;
        opt.textContent = `${sample.title} (${sample.mode})`;
        sampleSelect.appendChild(opt);
      });

      // Default load first sample
      if (samples.length > 0) {
        sampleSelect.value = samples[0].id;
        onSampleChange();
      }
    } catch (err) {
      console.error('Failed to load samples:', err);
    }
  }

  function onSampleChange() {
    const id = sampleSelect.value;
    const sample = samples.find((s) => s.id === id);
    if (!sample) return;

    sourceInput.value = sample.source;
    schemaInput.value = JSON.stringify(sample.schema, null, 2);
    optMode.value = sample.mode;

    updateGutter(sourceInput, sourceGutter);
    updateGutter(schemaInput, schemaGutter);
    updateLineCount(sourceInput, sourceMeta);

    runProcessing();
  }

  function formatSchemaJSON() {
    try {
      JSON.parse(schemaInput.value);
      // Change only whitespace outside JSON tokens, preserving numeric precision.
      const tokens = schemaInput.value.match(/"(?:[^"\\]|\\.)*"|[{}\[\],:]|[^{}\[\],:"\s]+/g);
      let depth = 0;
      schemaInput.value = tokens.map((token, index) => {
        if (token === '{' || token === '[') {
          depth++;
          return tokens[index + 1] === '}' || tokens[index + 1] === ']'
            ? token
            : token + '\n' + '  '.repeat(depth);
        }
        if (token === '}' || token === ']') {
          depth--;
          return tokens[index - 1] === '{' || tokens[index - 1] === '['
            ? token
            : '\n' + '  '.repeat(depth) + token;
        }
        if (token === ',') return ',\n' + '  '.repeat(depth);
        if (token === ':') return ': ';
        return token;
      }).join('');
      updateGutter(schemaInput, schemaGutter);
    } catch (err) {
      alert('Invalid JSON syntax: ' + err.message);
    }
  }

  function triggerLiveRun() {
    if (!optLive.checked) return;
    clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => {
      runProcessing();
    }, 300);
  }

  // Main Processing & Validation Pipeline
  async function runProcessing() {
    const source = sourceInput.value;
    const mode = optMode.value;
    const rich = optRich.checked;
    const validateSchema = schemaEnableToggle.checked;

    setStatus('running', 'Processing...');
    const startTime = performance.now();

    try {
      // 1. Compile AEON
      const compRes = await fetch('/api/compile', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          source: source,
          mode: mode,
          rich: rich,
        }),
      });
      const compData = await compRes.json();

      // Render Bindings and Tokens
      renderBindings(compData.bindings);
      renderTokens(compData.tokens);

      let allErrors = compData.errors || [];
      let allWarnings = compData.warnings || [];

      // 2. Validate AEOS Schema if enabled
      let schemaValidation = null;
      if (validateSchema && schemaInput.value.trim()) {
        let schemaObj = {};
        try {
          schemaObj = JSON.parse(schemaInput.value);
        } catch (e) {
          allErrors.push({
            code: 'INVALID_SCHEMA_JSON',
            path: '$',
            message: 'Schema JSON parse error: ' + e.message,
            phase: 'Schema Parsing',
          });
        }

        if (schemaObj && Object.keys(schemaObj).length > 0) {
          const valRes = await fetch('/api/validate', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            // Keep the authored number tokens for the validator's exact bound checks.
            body: `{"source":${JSON.stringify(source)},"schema":${schemaInput.value},"options":${JSON.stringify({
              mode: mode,
              trailingSeparatorDelimiterPolicy: optTrailing.value,
            })}}`,
          });
          schemaValidation = await valRes.json();
          if (schemaValidation.errors) {
            allErrors = allErrors.concat(
              schemaValidation.errors.map((e) => ({
                code: e.code,
                path: e.path,
                message: e.message,
                phase: e.phase || 'AEOS Validation',
                span: e.span,
              }))
            );
          }
          if (schemaValidation.warnings) {
            allWarnings = allWarnings.concat(
              schemaValidation.warnings.map((w) => ({
                code: w.code,
                path: w.path,
                message: w.message,
                phase: w.phase || 'AEOS Validation',
                span: w.span,
              }))
            );
          }
        }
      }

      const elapsed = (performance.now() - startTime).toFixed(1);
      execTime.textContent = `${elapsed} ms`;

      // Render AEOS Validation Pane
      renderAeosPane(schemaValidation, validateSchema);

      // Render Diagnostics
      renderDiagnostics(allErrors, allWarnings);

      // Update Header Status
      if (allErrors.length > 0) {
        setStatus('error', `${allErrors.length} Error${allErrors.length > 1 ? 's' : ''}`);
      } else if (allWarnings.length > 0) {
        setStatus('running', `${allWarnings.length} Warning${allWarnings.length > 1 ? 's' : ''}`);
      } else {
        setStatus('success', 'Valid');
      }
    } catch (err) {
      console.error('Processing error:', err);
      setStatus('error', 'Execution Error');
    }
  }

  function setStatus(type, text) {
    statusPill.className = `status-pill pill-${type}`;
    statusText.textContent = text;
  }

  function renderAeosPane(valData, isEnabled) {
    if (!isEnabled) {
      paneAeos.innerHTML = '<div class="empty-state">AEOS schema validation is disabled (enable in Schema tab)</div>';
      return;
    }
    if (!valData) {
      paneAeos.innerHTML = '<div class="empty-state">No schema provided</div>';
      return;
    }

    let html = '';

    // Status Card
    const ok = valData.ok && valData.compile_ok;
    html += `
      <div class="validation-card">
        <div class="validation-card-header">
          <div class="validation-title">
            <span>${ok ? '✅ Schema Conformance Passed' : '❌ Validation Errors Detected'}</span>
          </div>
          <span class="type-badge">${valData.events_count} AES Events Validated</span>
        </div>
        <p style="color: var(--text-secondary); font-size: 12px;">
          ${ok ? 'All schema invariants, presence rules, type constraints, and forms satisfied.' : 'One or more constraint checks failed against the provided schema.'}
        </p>
      </div>
    `;

    // Guarantees
    if (valData.guarantees && Object.keys(valData.guarantees).length > 0) {
      html += `
        <div class="validation-card">
          <div class="validation-title" style="margin-bottom: 8px;">
            <span>🛡️ Active Guarantees</span>
          </div>
          <table class="data-table">
            <thead>
              <tr>
                <th>Path</th>
                <th>Guarantees Asserted</th>
              </tr>
            </thead>
            <tbody>
      `;
      for (const [path, tags] of Object.entries(valData.guarantees)) {
        html += `
          <tr>
            <td class="code-cell"><code>${escapeHTML(path)}</code></td>
            <td>
              <div class="guarantee-pills">
                ${tags.map((t) => `<span class="guarantee-tag">${escapeHTML(t)}</span>`).join('')}
              </div>
            </td>
          </tr>
        `;
      }
      html += `
            </tbody>
          </table>
        </div>
      `;
    }

    // Diagnostics if any
    if (valData.errors && valData.errors.length > 0) {
      html += `<div class="validation-title" style="margin: 16px 0 8px 0; color: var(--danger-color);">Validation Diagnostics (${valData.errors.length})</div>`;
      valData.errors.forEach((err) => {
        html += `
          <div class="diagnostic-item">
            <div class="diag-header">
              <span class="diag-code">${escapeHTML(err.code)}</span>
              <span class="diag-path">${escapeHTML(err.path || '$')}</span>
            </div>
            <div class="diag-message">${escapeHTML(err.message)}</div>
          </div>
        `;
      });
    }

    paneAeos.innerHTML = html;
  }

  function renderBindings(bindings) {
    if (!bindings || bindings.length === 0) {
      paneBindings.innerHTML = '<div class="empty-state">No bindings projected</div>';
      return;
    }

    let html = `
      <table class="data-table">
        <thead>
          <tr>
            <th>Canonical Path</th>
            <th>Datatype</th>
            <th>Value Kind</th>
            <th>Raw Lexeme</th>
          </tr>
        </thead>
        <tbody>
    `;

    bindings.forEach((b) => {
      html += `
        <tr>
          <td class="code-cell"><code>${escapeHTML(b.path)}</code></td>
          <td><span class="type-badge">${escapeHTML(b.datatype || 'none')}</span></td>
          <td class="code-cell">${escapeHTML(b.value_kind || 'ScalarLiteral')}</td>
          <td class="code-cell"><code>${escapeHTML(b.raw || '')}</code></td>
        </tr>
      `;
    });

    html += `</tbody></table>`;
    paneBindings.innerHTML = html;
  }

  function renderDiagnostics(errors, warnings) {
    const total = errors.length + warnings.length;
    diagCount.textContent = total;
    diagCount.className = total > 0 ? 'badge badge-error' : 'badge';

    if (total === 0) {
      paneDiagnostics.innerHTML = '<div class="empty-state">✨ Clean compilation and validation. Zero diagnostics!</div>';
      return;
    }

    let html = '';
    errors.forEach((err) => {
      html += `
        <div class="diagnostic-item">
          <div class="diag-header">
            <span class="diag-code">❌ ${escapeHTML(err.code || 'ERROR')}</span>
            <span class="diag-path">${escapeHTML(err.path || '$')} ${err.span ? `[${err.span[0]}:${err.span[1]}]` : ''}</span>
          </div>
          <div class="diag-message">${escapeHTML(err.message)}</div>
        </div>
      `;
    });

    warnings.forEach((warn) => {
      html += `
        <div class="diagnostic-item diag-warning">
          <div class="diag-header">
            <span class="diag-code">⚠️ ${escapeHTML(warn.code || 'WARNING')}</span>
            <span class="diag-path">${escapeHTML(warn.path || '$')}</span>
          </div>
          <div class="diag-message">${escapeHTML(warn.message)}</div>
        </div>
      `;
    });

    paneDiagnostics.innerHTML = html;
  }

  function renderTokens(tokens) {
    if (!tokens || tokens.length === 0) {
      paneTokens.innerHTML = '<div class="empty-state">No tokens emitted</div>';
      return;
    }

    let html = `
      <table class="data-table">
        <thead>
          <tr>
            <th>Line:Col</th>
            <th>Token Kind</th>
            <th>Lexeme</th>
            <th>Byte Span</th>
          </tr>
        </thead>
        <tbody>
    `;

    tokens.forEach((t) => {
      html += `
        <tr>
          <td class="code-cell">${t.line}:${t.column}</td>
          <td><span class="type-badge">${escapeHTML(t.kind)}</span></td>
          <td class="code-cell"><code>${escapeHTML(t.text)}</code></td>
          <td class="code-cell">[${t.start}, ${t.end}]</td>
        </tr>
      `;
    });

    html += `</tbody></table>`;
    paneTokens.innerHTML = html;
  }

  function escapeHTML(str) {
    if (str === null || str === undefined) return '';
    return String(str)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#039;');
  }

  // Start app
  init();
})();
