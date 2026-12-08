(() => {
  const DEFAULT_MCP_PORT = 8765;

  const LICENSE_SUMMARY = [
    {
      section: 'Go 코어 · 렌더링 · 데스크톱 엔진',
      items: [
        { name: 'pdfcpu', license: 'Apache-2.0' },
        { name: 'go-pdfium (Wazero WASM)', license: 'MIT' },
        {
          name: 'PDFium WASM & 서드파티 모듈',
          license: 'BSD-3-Clause',
          note: 'FreeType (FTL), OpenJPEG (BSD-2-Clause), LittleCMS (MIT), libjpeg-turbo (IJG/BSD), libpng, zlib 등 포함',
        },
        { name: 'wazero', license: 'Apache-2.0' },
        { name: 'modelcontextprotocol/go-sdk', license: 'Apache-2.0 / MIT' },
        { name: 'Wails v3', license: 'MIT' },
        { name: 'hhrutter/tiff', license: 'BSD-3-Clause' },
        { name: 'golang.org/x/image', license: 'BSD-3-Clause' },
        { name: 'google/uuid', license: 'BSD-3-Clause' },
        { name: 'winicon / winres', license: 'MIT' },
      ],
    },
  ];

  const state = {
    activeTab: 'merge',
    pdfFiles: [],      // used by merge (multi) and single-PDF tabs (index 0)
    imageFiles: [],    // used by img2pdf
    rotateAngle: 90,
    busy: false,
    lastOutputPath: '',
    aboutOpen: false,
    aboutInfo: {
      name: 'PDF Tools',
      version: '-',
      description: '경량 PDF 편집·변환 도구',
    },
    mcp: {
      enabled: false,
      running: false,
      port: DEFAULT_MCP_PORT,
      endpoint: `http://127.0.0.1:${DEFAULT_MCP_PORT}/mcp`,
      error: '',
    },
    mcpPortInput: String(DEFAULT_MCP_PORT),
    mcpBusy: false,
    licenseMode: 'summary',
    licenseFullText: '',
    licenseLoading: false,
    licenseError: '',
    options: {
      mergeName: '합치기_결과.pdf',
      deletePages: '2, last',
      deleteOverwrite: false,
      extractPages: '1-3, odd',
      extractSplit: false,
      rotatePages: 'all',
      rotateOverwrite: false,
      reorderExpr: 'last-1',
      reorderOverwrite: false,
      imgFormat: 'png',
      imgDpi: 150,
      imgPages: 'all',
      img2pdfSize: 'a4',
    },
  };

  async function apiRequest(url, options) {
    const resp = await fetch(url, options);
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      throw new Error(data.error || `요청 실패 (${resp.status})`);
    }
    return data;
  }

  function apiGet(url) {
    return apiRequest(url, { method: 'GET' });
  }

  function apiPost(url, body) {
    return apiRequest(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body || {}),
    });
  }

  function formatBytes(bytes) {
    if (!bytes || bytes <= 0) return '0 B';
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
  }

  function setStatus(msg, kind = '', outputPath = '') {
    const el = document.getElementById('status-text');
    const revealBtn = document.getElementById('btn-reveal');
    el.textContent = msg;
    el.className = 'status-text' + (kind ? ` ${kind}` : '');
    state.lastOutputPath = outputPath || '';
    revealBtn.style.display = state.lastOutputPath ? 'inline-block' : 'none';
  }

  function getActiveFiles() {
    if (state.activeTab === 'img2pdf') return state.imageFiles;
    if (state.activeTab === 'merge') return state.pdfFiles;
    return state.pdfFiles.length > 0 ? [state.pdfFiles[0]] : [];
  }

  function appendIncomingFiles(items) {
    if (!Array.isArray(items) || items.length === 0) return;

    const pdfs = items.filter((f) => f.kind === 'pdf');
    const imgs = items.filter((f) => f.kind === 'image');

    if (state.activeTab === 'img2pdf') {
      if (imgs.length === 0) {
        setStatus('이미지→PDF 탭에서는 PNG/JPG 파일만 추가할 수 있습니다.', 'err');
        return;
      }
      state.imageFiles.push(...imgs);
      setStatus(`${imgs.length}개 이미지 추가됨 (총 ${state.imageFiles.length}개)`);
    } else if (state.activeTab === 'merge') {
      if (pdfs.length === 0) {
        setStatus('PDF 파일만 합칠 수 있습니다.', 'err');
        return;
      }
      pdfs.forEach((f) => {
        if (!f.pages) f.pages = 'all';
      });
      state.pdfFiles.push(...pdfs);
      setStatus(`${pdfs.length}개 PDF 추가됨 (총 ${state.pdfFiles.length}개)`);
    } else {
      if (pdfs.length === 0) {
        setStatus('PDF 파일을 드롭하거나 선택해 주세요.', 'err');
        return;
      }
      state.pdfFiles = [pdfs[0]];
      const f = pdfs[0];
      if (f.wrong_password) {
        setStatus('비밀번호가 올바르지 않습니다. 다시 입력해 주세요.', 'err');
      } else if (f.needs_password) {
        setStatus(`암호가 걸린 PDF입니다. 비밀번호를 입력해 잠금 해제하세요.`, 'err');
      } else if (f.error) {
        setStatus(f.error, 'err');
      } else {
        setStatus(`로드됨: ${f.file_name} (${f.page_count}페이지 · ${f.size_label})`);
      }
    }
    render();
  }

  function renderFileList() {
    const listEl = document.getElementById('file-list');
    const hintEl = document.getElementById('drop-hint');
    const clearBtn = document.getElementById('btn-clear');
    const pwBar = document.getElementById('password-bar');

    if (state.activeTab === 'img2pdf') {
      hintEl.textContent = '이미지 파일(PNG, JPG)을 드래그 앤 드롭하세요 (목록을 끌어 순서 변경)';
    } else if (state.activeTab === 'merge') {
      hintEl.textContent = '합칠 PDF 파일들을 드래그 앤 드롭하세요 (끌어서 순서 변경 · 페이지 범위 지정)';
    } else {
      hintEl.textContent = 'PDF 파일을 드래그 앤 드롭하세요 (미리보기 없음 · 헤더 정보 즉시 표시)';
    }

    const files = getActiveFiles();
    const isMulti = state.activeTab === 'merge' || state.activeTab === 'img2pdf';
    const showSort = isMulti && files.length > 1;
    document.getElementById('btn-sort-asc').style.display = showSort ? 'inline-block' : 'none';
    document.getElementById('btn-sort-desc').style.display = showSort ? 'inline-block' : 'none';
    clearBtn.style.display = files.length > 0 ? 'inline-block' : 'none';

    const needsPw = state.activeTab !== 'img2pdf' && files.some((f) => f.needs_password || f.encrypted);
    pwBar.style.display = needsPw ? 'flex' : 'none';

    if (files.length === 0) {
      listEl.innerHTML = `<div class="empty-state">파일을 이 영역에 끌어다 놓거나 <strong>+ 파일 선택</strong> 버튼을 누르세요.</div>`;
      return;
    }

    listEl.innerHTML = '';
    files.forEach((f, idx) => {
      const row = document.createElement('div');
      row.className = 'file-row' + (isMulti && files.length > 1 ? ' draggable-row' : '');
      row.dataset.index = String(idx);

      if (isMulti) {
        const handle = document.createElement('span');
        handle.className = 'drag-handle';
        handle.textContent = '⋮⋮';
        handle.title = '드래그하여 순서 변경';
        row.appendChild(handle);
      }

      const main = document.createElement('div');
      main.className = 'file-main';

      const nameSpan = document.createElement('span');
      nameSpan.className = 'file-name';
      nameSpan.textContent = isMulti ? `${idx + 1}. ${f.file_name}` : f.file_name;
      nameSpan.title = f.path;

      const metaSpan = document.createElement('span');
      metaSpan.className = 'file-meta' + (f.error ? ' err' : '');
      if (f.error && !f.needs_password) {
        metaSpan.textContent = f.error;
      } else if (f.kind === 'image') {
        metaSpan.textContent = `${f.size_label} · ${formatBytes(f.file_size_bytes)}`;
      } else if (f.wrong_password) {
        metaSpan.textContent = `암호가 올바르지 않습니다 · ${formatBytes(f.file_size_bytes)}`;
      } else if (f.needs_password) {
        metaSpan.textContent = `암호 잠금 · ${formatBytes(f.file_size_bytes)}`;
      } else {
        metaSpan.textContent = `총 ${f.page_count}페이지 · ${f.size_label} · ${formatBytes(f.file_size_bytes)}`;
      }

      main.appendChild(nameSpan);
      main.appendChild(metaSpan);
      row.appendChild(main);

      const ctrls = document.createElement('div');
      ctrls.className = 'file-ctrls';

      if (state.activeTab === 'merge') {
        const pageInput = document.createElement('input');
        pageInput.type = 'text';
        pageInput.className = 'merge-pages-input';
        pageInput.value = f.pages || 'all';
        pageInput.placeholder = 'all / 1-3';
        pageInput.title = '합칠 페이지 범위 (예: all, 1-3, 5, last-1)';
        pageInput.oninput = (e) => {
          f.pages = e.target.value;
        };
        ctrls.appendChild(pageInput);
      }

      if (isMulti) {
        const upBtn = document.createElement('button');
        upBtn.className = 'icon-btn';
        upBtn.textContent = '▲';
        upBtn.title = '위로 이동';
        upBtn.disabled = idx === 0;
        upBtn.onclick = () => moveFile(idx, -1);

        const downBtn = document.createElement('button');
        downBtn.className = 'icon-btn';
        downBtn.textContent = '▼';
        downBtn.title = '아래로 이동';
        downBtn.disabled = idx === files.length - 1;
        downBtn.onclick = () => moveFile(idx, 1);

        ctrls.appendChild(upBtn);
        ctrls.appendChild(downBtn);
      }

      const delBtn = document.createElement('button');
      delBtn.className = 'icon-btn';
      delBtn.textContent = '✕';
      delBtn.title = '목록에서 제거';
      delBtn.onclick = () => removeFile(idx);
      ctrls.appendChild(delBtn);

      row.appendChild(ctrls);

      if (isMulti && files.length > 1) {
        attachRowDragReorder(row, idx, listEl);
      }

      listEl.appendChild(row);
    });
  }

  function attachRowDragReorder(row, fromIdx, listEl) {
    row.addEventListener('pointerdown', (e) => {
      if (e.button !== 0 || state.busy) return;
      if (e.target.closest('input, button, select, textarea')) return;

      const startY = e.clientY;
      let active = false;
      let targetSlot = fromIdx;

      const clearIndicators = () => {
        listEl.querySelectorAll('.file-row').forEach((r) => {
          r.classList.remove('drop-before', 'drop-after');
        });
      };

      const computeTargetSlot = (clientY) => {
        const rows = Array.from(listEl.querySelectorAll('.file-row'));
        for (let i = 0; i < rows.length; i++) {
          const rect = rows[i].getBoundingClientRect();
          if (clientY < rect.top + rect.height / 2) {
            return { slot: i, rows };
          }
        }
        return { slot: rows.length, rows };
      };

      const onMove = (ev) => {
        if (!active) {
          if (Math.abs(ev.clientY - startY) < 4) return;
          active = true;
          row.classList.add('is-dragging');
          document.body.classList.add('is-reordering');
        }

        const { slot, rows } = computeTargetSlot(ev.clientY);
        targetSlot = slot;
        clearIndicators();

        const destIdx = targetSlot > fromIdx ? targetSlot - 1 : targetSlot;
        if (destIdx === fromIdx || rows.length === 0) return;

        if (targetSlot < rows.length) {
          rows[targetSlot].classList.add('drop-before');
        } else {
          rows[rows.length - 1].classList.add('drop-after');
        }
      };

      const cleanup = () => {
        window.removeEventListener('pointermove', onMove);
        window.removeEventListener('pointerup', onUp);
        window.removeEventListener('pointercancel', onCancel);
        row.classList.remove('is-dragging');
        document.body.classList.remove('is-reordering');
        clearIndicators();
      };

      const onUp = () => {
        const wasActive = active;
        cleanup();
        if (!wasActive) return;

        const destIdx = targetSlot > fromIdx ? targetSlot - 1 : targetSlot;
        if (destIdx === fromIdx) return;

        const arr = state.activeTab === 'img2pdf' ? state.imageFiles : state.pdfFiles;
        const [moved] = arr.splice(fromIdx, 1);
        arr.splice(destIdx, 0, moved);
        renderFileList();
      };

      const onCancel = () => {
        cleanup();
      };

      window.addEventListener('pointermove', onMove);
      window.addEventListener('pointerup', onUp);
      window.addEventListener('pointercancel', onCancel);
    });
  }

  function moveFile(idx, delta) {
    const arr = state.activeTab === 'img2pdf' ? state.imageFiles : state.pdfFiles;
    const target = idx + delta;
    if (target < 0 || target >= arr.length) return;
    [arr[idx], arr[target]] = [arr[target], arr[idx]];
    renderFileList();
  }

  function removeFile(idx) {
    if (state.activeTab === 'img2pdf') {
      state.imageFiles.splice(idx, 1);
    } else if (state.activeTab === 'merge') {
      state.pdfFiles.splice(idx, 1);
    } else {
      state.pdfFiles = [];
    }
    render();
  }

  function renderOptions() {
    const panel = document.getElementById('options-panel');
    const tab = state.activeTab;

    if (tab === 'merge') {
      panel.innerHTML = `
        <div class="opt-group">
          <span class="opt-label">출력 파일명:</span>
          <input id="opt-merge-name" class="input-sm" style="width: 190px;" value="${escapeAttr(state.options.mergeName)}" />
        </div>
        <button id="btn-run" class="btn-primary">합치기 실행</button>`;
      document.getElementById('opt-merge-name').oninput = (e) => (state.options.mergeName = e.target.value);
    } else if (tab === 'delete') {
      panel.innerHTML = `
        <div class="opt-group">
          <span class="opt-label">지울 페이지:</span>
          <input id="opt-del-pages" class="input-sm" style="width: 165px;" value="${escapeAttr(state.options.deletePages)}" placeholder="예: 2, 5-7, last" />
          <label class="check-label"><input type="checkbox" id="opt-del-ov" ${state.options.deleteOverwrite ? 'checked' : ''} /> 원본 덮어쓰기</label>
        </div>
        <button id="btn-run" class="btn-primary">지우기 및 저장</button>`;
      document.getElementById('opt-del-pages').oninput = (e) => (state.options.deletePages = e.target.value);
      document.getElementById('opt-del-ov').onchange = (e) => (state.options.deleteOverwrite = e.target.checked);
    } else if (tab === 'extract') {
      panel.innerHTML = `
        <div class="opt-group">
          <span class="opt-label">추출 범위:</span>
          <input id="opt-ext-pages" class="input-sm" style="width: 155px;" value="${escapeAttr(state.options.extractPages)}" placeholder="예: 1-3, 5, odd" />
          <label class="check-label"><input type="checkbox" id="opt-ext-split" ${state.options.extractSplit ? 'checked' : ''} /> 페이지별 개별 저장</label>
        </div>
        <button id="btn-run" class="btn-primary">추출 실행</button>`;
      document.getElementById('opt-ext-pages').oninput = (e) => (state.options.extractPages = e.target.value);
      document.getElementById('opt-ext-split').onchange = (e) => (state.options.extractSplit = e.target.checked);
    } else if (tab === 'rotate') {
      const angles = [90, 180, 270]
        .map((deg) => `<button class="seg-btn ${state.rotateAngle === deg ? 'active' : ''}" data-deg="${deg}">${deg}°</button>`)
        .join('');
      panel.innerHTML = `
        <div class="opt-group">
          <span class="opt-label">대상:</span>
          <input id="opt-rot-pages" class="input-sm" style="width: 110px;" value="${escapeAttr(state.options.rotatePages)}" placeholder="all 또는 1-3" />
          <div class="seg-group" id="rot-angles">${angles}</div>
          <label class="check-label"><input type="checkbox" id="opt-rot-ov" ${state.options.rotateOverwrite ? 'checked' : ''} /> 덮어쓰기</label>
        </div>
        <button id="btn-run" class="btn-primary">회전 적용</button>`;
      document.getElementById('opt-rot-pages').oninput = (e) => (state.options.rotatePages = e.target.value);
      document.getElementById('opt-rot-ov').onchange = (e) => (state.options.rotateOverwrite = e.target.checked);
      document.querySelectorAll('#rot-angles .seg-btn').forEach((btn) => {
        btn.onclick = () => {
          state.rotateAngle = Number(btn.dataset.deg);
          renderOptions();
        };
      });
    } else if (tab === 'reorder') {
      panel.innerHTML = `
        <div class="opt-group">
          <span class="opt-label">새 순서:</span>
          <input id="opt-reorder" class="input-sm" style="width: 150px;" value="${escapeAttr(state.options.reorderExpr)}" placeholder="3, 1, 2, 4-last" />
          <span class="opt-hint">예: 역순은 last-1</span>
          <label class="check-label"><input type="checkbox" id="opt-reord-ov" ${state.options.reorderOverwrite ? 'checked' : ''} /> 덮어쓰기</label>
        </div>
        <button id="btn-run" class="btn-primary">순서 적용</button>`;
      document.getElementById('opt-reorder').oninput = (e) => (state.options.reorderExpr = e.target.value);
      document.getElementById('opt-reord-ov').onchange = (e) => (state.options.reorderOverwrite = e.target.checked);
    } else if (tab === 'pdf2img') {
      panel.innerHTML = `
        <div class="opt-group">
          <select id="opt-img-fmt" class="select-sm">
            <option value="png" ${state.options.imgFormat === 'png' ? 'selected' : ''}>PNG</option>
            <option value="jpg" ${state.options.imgFormat === 'jpg' ? 'selected' : ''}>JPG</option>
          </select>
          <select id="opt-img-dpi" class="select-sm">
            <option value="72" ${state.options.imgDpi === 72 ? 'selected' : ''}>72 DPI</option>
            <option value="150" ${state.options.imgDpi === 150 ? 'selected' : ''}>150 DPI</option>
            <option value="200" ${state.options.imgDpi === 200 ? 'selected' : ''}>200 DPI</option>
            <option value="300" ${state.options.imgDpi === 300 ? 'selected' : ''}>300 DPI</option>
          </select>
          <span class="opt-label">범위:</span>
          <input id="opt-img-pages" class="input-sm" style="width: 110px;" value="${escapeAttr(state.options.imgPages)}" placeholder="all 또는 1-5" />
        </div>
        <button id="btn-run" class="btn-primary">이미지 변환</button>`;
      document.getElementById('opt-img-fmt').onchange = (e) => (state.options.imgFormat = e.target.value);
      document.getElementById('opt-img-dpi').onchange = (e) => (state.options.imgDpi = Number(e.target.value));
      document.getElementById('opt-img-pages').oninput = (e) => (state.options.imgPages = e.target.value);
    } else if (tab === 'img2pdf') {
      panel.innerHTML = `
        <div class="opt-group">
          <span class="opt-label">용지 크기:</span>
          <select id="opt-i2p-size" class="select-sm">
            <option value="a3" ${state.options.img2pdfSize === 'a3' ? 'selected' : ''}>A3 맞춤</option>
            <option value="a4" ${state.options.img2pdfSize === 'a4' ? 'selected' : ''}>A4 맞춤</option>
            <option value="original" ${state.options.img2pdfSize === 'original' ? 'selected' : ''}>이미지 원본 크기</option>
          </select>
        </div>
        <button id="btn-run" class="btn-primary">PDF 생성</button>`;
      document.getElementById('opt-i2p-size').onchange = (e) => (state.options.img2pdfSize = e.target.value);
    }

    const runBtn = document.getElementById('btn-run');
    if (runBtn) {
      runBtn.disabled = state.busy;
      runBtn.onclick = runCurrentAction;
    }
  }

  function escapeAttr(s) {
    return String(s || '')
      .replace(/&/g, '&amp;')
      .replace(/"/g, '&quot;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;');
  }

  let pendingConfirmResolve = null;

  function closeConfirmModal(confirmed) {
    const modal = document.getElementById('confirm-modal');
    if (modal) modal.style.display = 'none';
    if (pendingConfirmResolve) {
      const resolve = pendingConfirmResolve;
      pendingConfirmResolve = null;
      resolve(Boolean(confirmed));
    }
  }

  function requestOverwriteConfirm(fileName) {
    const modal = document.getElementById('confirm-modal');
    const msgEl = document.getElementById('confirm-message');
    if (!modal || !msgEl) {
      return Promise.resolve(true);
    }
    if (pendingConfirmResolve) {
      closeConfirmModal(false);
    }
    msgEl.textContent = `원본 파일(${fileName || '선택한 PDF'})을 덮어씁니다. 계속할까요?`;
    modal.style.display = 'flex';
    return new Promise((resolve) => {
      pendingConfirmResolve = resolve;
    });
  }

  function willOverwriteOriginal(tab) {
    if (tab === 'delete') return Boolean(state.options.deleteOverwrite);
    if (tab === 'rotate') return Boolean(state.options.rotateOverwrite);
    if (tab === 'reorder') return Boolean(state.options.reorderOverwrite);
    return false;
  }

  async function runCurrentAction() {
    const files = getActiveFiles();
    if (files.length === 0) {
      setStatus('먼저 파일을 추가해 주세요.', 'err');
      return;
    }

    if (willOverwriteOriginal(state.activeTab)) {
      const confirmed = await requestOverwriteConfirm(files[0].file_name);
      if (!confirmed) {
        setStatus('원본 덮어쓰기가 취소되었습니다.');
        return;
      }
    }

    const pw = document.getElementById('pdf-password').value || '';
    state.busy = true;
    renderOptions();
    setStatus('작업 처리 중...');

    try {
      const tab = state.activeTab;
      if (tab === 'merge') {
        const mergeInputs = files.map((f) => ({ path: f.path, pages: (f.pages || 'all').trim() || 'all' }));
        const res = await apiPost('/api/merge', {
          inputs: mergeInputs,
          output_name: state.options.mergeName,
          password: pw,
        });
        setStatus(`합치기 완료 (${res.merged_count}개 파일 · 총 ${res.total_pages}페이지)`, 'ok', res.output_path);
      } else if (tab === 'delete') {
        const res = await apiPost('/api/delete', {
          input_path: files[0].path,
          pages: state.options.deletePages,
          overwrite: state.options.deleteOverwrite,
          password: pw,
        });
        setStatus(`지우기 완료 (${res.deleted_pages.length}페이지 지움 · 남은 ${res.remaining_pages}페이지)`, 'ok', res.output_path);
      } else if (tab === 'extract') {
        const res = await apiPost('/api/extract', {
          input_path: files[0].path,
          pages: state.options.extractPages,
          split: state.options.extractSplit,
          password: pw,
        });
        setStatus(`추출 완료 (${res.extracted_pages.length}페이지 · ${res.output_paths.length}개 파일)`, 'ok', res.output_paths[0]);
      } else if (tab === 'rotate') {
        const res = await apiPost('/api/rotate', {
          input_path: files[0].path,
          angle: state.rotateAngle,
          pages: state.options.rotatePages,
          overwrite: state.options.rotateOverwrite,
          password: pw,
        });
        setStatus(`회전 완료 (${res.angle}° · ${res.rotated_pages.length}페이지)`, 'ok', res.output_path);
      } else if (tab === 'reorder') {
        const res = await apiPost('/api/reorder', {
          input_path: files[0].path,
          order: state.options.reorderExpr,
          overwrite: state.options.reorderOverwrite,
          password: pw,
        });
        setStatus(`순서 변경 완료 (총 ${res.total_pages}페이지)`, 'ok', res.output_path);
      } else if (tab === 'pdf2img') {
        const res = await apiPost('/api/pdf-to-images', {
          input_path: files[0].path,
          pages: state.options.imgPages,
          format: state.options.imgFormat,
          dpi: state.options.imgDpi,
          password: pw,
        });
        setStatus(`이미지 변환 완료 (${res.count}장 저장됨)`, 'ok', res.output_dir);
      } else if (tab === 'img2pdf') {
        const res = await apiPost('/api/images-to-pdf', {
          input_paths: files.map((f) => f.path),
          page_size: state.options.img2pdfSize,
        });
        setStatus(`PDF 생성 완료 (총 ${res.page_count}페이지)`, 'ok', res.output_path);
      }
    } catch (err) {
      setStatus(err && err.message ? err.message : String(err), 'err');
    } finally {
      state.busy = false;
      renderOptions();
    }
  }

  // --- 프로그램 정보 모달 (ⓘ) & MCP HTTP 설정 ---

  function renderLicenseSummary() {
    const container = document.getElementById('license-summary-box');
    container.innerHTML = '';
    LICENSE_SUMMARY.forEach((group) => {
      const sec = document.createElement('div');
      const title = document.createElement('div');
      title.className = 'license-group-title';
      title.textContent = group.section;
      sec.appendChild(title);

      const ul = document.createElement('ul');
      ul.className = 'license-list';
      group.items.forEach((item) => {
        const li = document.createElement('li');
        li.className = 'license-item';

        const row = document.createElement('div');
        row.className = 'license-item-row';

        const nameEl = document.createElement('span');
        nameEl.className = 'license-pkg';
        nameEl.textContent = item.name;

        const tagEl = document.createElement('span');
        tagEl.className = 'license-tag';
        tagEl.textContent = item.license;

        row.appendChild(nameEl);
        row.appendChild(tagEl);
        li.appendChild(row);

        if (item.note) {
          const noteEl = document.createElement('div');
          noteEl.className = 'license-note';
          noteEl.textContent = item.note;
          li.appendChild(noteEl);
        }
        ul.appendChild(li);
      });
      sec.appendChild(ul);
      container.appendChild(sec);
    });
  }

  function currentPreviewEndpoint() {
    const trimmed = state.mcpPortInput.trim();
    const numeric = /^\d+$/.test(trimmed) ? Number(trimmed) : NaN;
    const port = Number.isInteger(numeric) && numeric >= 1 && numeric <= 65535
      ? numeric
      : (state.mcp.port || DEFAULT_MCP_PORT);
    return {
      port,
      dirty: trimmed !== String(state.mcp.port || DEFAULT_MCP_PORT),
      endpoint: (state.mcp.running && trimmed === String(state.mcp.port) && state.mcp.endpoint)
        ? state.mcp.endpoint
        : `http://127.0.0.1:${port}/mcp`,
    };
  }

  function renderAboutModal() {
    const modal = document.getElementById('about-modal');
    if (!modal) return;
    modal.style.display = state.aboutOpen ? 'flex' : 'none';
    if (!state.aboutOpen) return;

    document.getElementById('about-name').textContent = state.aboutInfo.name || 'PDF Tools';
    document.getElementById('about-version').textContent = state.aboutInfo.version || '-';
    document.getElementById('about-desc').textContent = state.aboutInfo.description || '경량 PDF 편집·변환 도구';

    const radioIco = document.getElementById('mcp-radio-ico');
    const stateBadge = document.getElementById('mcp-state-badge');
    const switchBtn = document.getElementById('mcp-switch');
    const portInput = document.getElementById('mcp-port-input');
    const applyBtn = document.getElementById('btn-mcp-apply');
    const endpointText = document.getElementById('mcp-endpoint-text');
    const errText = document.getElementById('mcp-error-text');

    const isRunning = Boolean(state.mcp.running);
    const isEnabled = Boolean(state.mcp.enabled);
    radioIco.className.baseVal = 'about-ico' + (isRunning ? ' on' : '');
    stateBadge.textContent = isRunning ? '실행 중' : '꺼짐';
    stateBadge.className = 'mcp-state-badge' + (isRunning ? ' on' : '');
    switchBtn.className = 'switch-btn' + (isEnabled ? ' on' : '');
    switchBtn.setAttribute('aria-checked', isEnabled ? 'true' : 'false');
    switchBtn.disabled = state.mcpBusy;

    if (portInput.value !== state.mcpPortInput) {
      portInput.value = state.mcpPortInput;
    }
    portInput.disabled = state.mcpBusy;

    const preview = currentPreviewEndpoint();
    applyBtn.style.display = preview.dirty ? 'inline-block' : 'none';
    applyBtn.disabled = state.mcpBusy;
    endpointText.textContent = preview.endpoint;

    if (state.mcp.error) {
      errText.textContent = state.mcp.error;
      errText.style.display = 'block';
    } else {
      errText.textContent = '';
      errText.style.display = 'none';
    }

    const isFull = state.licenseMode === 'full';
    document.getElementById('btn-lic-summary').classList.toggle('active', !isFull);
    document.getElementById('btn-lic-full').classList.toggle('active', isFull);
    document.getElementById('btn-lic-copy').style.display = isFull ? 'inline-block' : 'none';
    document.getElementById('btn-lic-copy').disabled = !state.licenseFullText;
    document.getElementById('license-summary-box').style.display = isFull ? 'none' : 'block';
    document.getElementById('license-full-box').style.display = isFull ? 'block' : 'none';

    const statusEl = document.getElementById('license-full-status');
    const preEl = document.getElementById('license-full-pre');
    if (isFull) {
      if (state.licenseLoading) {
        statusEl.textContent = 'THIRD_PARTY_LICENSES.txt 불러오는 중...';
        statusEl.style.display = 'block';
        preEl.textContent = '';
      } else if (state.licenseError) {
        statusEl.textContent = state.licenseError;
        statusEl.style.display = 'block';
        preEl.textContent = '';
      } else {
        statusEl.style.display = 'none';
        preEl.textContent = state.licenseFullText;
      }
    }
  }

  function parsePortInput() {
    const trimmed = state.mcpPortInput.trim();
    if (!/^\d+$/.test(trimmed)) {
      state.mcp.error = '포트 번호는 1~65535 사이의 정수여야 합니다.';
      renderAboutModal();
      return null;
    }
    const parsed = Number(trimmed);
    if (!Number.isInteger(parsed) || parsed < 1 || parsed > 65535) {
      state.mcp.error = '포트 번호는 1~65535 사이의 정수여야 합니다.';
      renderAboutModal();
      return null;
    }
    return parsed;
  }

  async function applyMCPConfig(enabled, port) {
    state.mcpBusy = true;
    state.mcp.error = '';
    renderAboutModal();
    try {
      const next = await apiPost('/api/mcp/config', { enabled, port });
      state.mcp = {
        enabled: Boolean(next.enabled),
        running: Boolean(next.running),
        port: next.port || port,
        endpoint: next.endpoint || `http://127.0.0.1:${next.port || port}/mcp`,
        error: next.error || '',
      };
      state.mcpPortInput = String(state.mcp.port);
    } catch (err) {
      state.mcp.error = err && err.message ? err.message : 'MCP 서버 설정 변경에 실패했습니다.';
    } finally {
      state.mcpBusy = false;
      renderAboutModal();
    }
  }

  async function loadFullLicenses() {
    if (state.licenseFullText || state.licenseLoading) return;
    state.licenseLoading = true;
    state.licenseError = '';
    renderAboutModal();
    try {
      const resp = await fetch('/api/licenses');
      if (!resp.ok) {
        throw new Error(`라이선스 전문을 불러오지 못했습니다 (${resp.status})`);
      }
      state.licenseFullText = await resp.text();
    } catch (err) {
      state.licenseError = err && err.message ? err.message : '라이선스 전문을 불러오지 못했습니다.';
    } finally {
      state.licenseLoading = false;
      renderAboutModal();
    }
  }

  function openAboutModal() {
    state.aboutOpen = true;
    state.licenseMode = 'summary';
    renderAboutModal();

    apiGet('/api/about')
      .then((info) => {
        if (info && info.version) {
          state.aboutInfo = info;
          renderAboutModal();
        }
      })
      .catch(() => {});

    apiGet('/api/mcp/status')
      .then((st) => {
        state.mcp = {
          enabled: Boolean(st.enabled),
          running: Boolean(st.running),
          port: st.port || DEFAULT_MCP_PORT,
          endpoint: st.endpoint || `http://127.0.0.1:${st.port || DEFAULT_MCP_PORT}/mcp`,
          error: st.error || '',
        };
        state.mcpPortInput = String(state.mcp.port);
        renderAboutModal();
      })
      .catch((err) => {
        state.mcp.error = err && err.message ? err.message : 'MCP 서버 상태를 불러오지 못했습니다.';
        renderAboutModal();
      });
  }

  function closeAboutModal() {
    if (!state.aboutOpen) return;
    state.aboutOpen = false;
    renderAboutModal();
  }

  function sortActiveFiles(dir) {
    if (state.activeTab !== 'merge' && state.activeTab !== 'img2pdf') return;
    const arr = state.activeTab === 'img2pdf' ? state.imageFiles : state.pdfFiles;
    if (arr.length <= 1) return;
    const cmp = (a, b) => {
      const nameCmp = (a.file_name || '').localeCompare(b.file_name || '', undefined, {
        numeric: true,
        sensitivity: 'base',
      });
      if (nameCmp !== 0) return nameCmp;
      return (a.path || '').localeCompare(b.path || '', undefined, {
        numeric: true,
        sensitivity: 'base',
      });
    };
    arr.sort((a, b) => (dir === 'desc' ? -cmp(a, b) : cmp(a, b)));
    setStatus(`파일 이름 ${dir === 'desc' ? '내림차순' : '오름차순'}으로 정렬됨`);
    renderFileList();
  }

  async function initWailsDropBridge() {
    try {
      const head = await fetch('/wails/runtime.js', { method: 'HEAD' });
      if (!head.ok) return;
      const runtime = await import('/wails/runtime.js');
      if (runtime && runtime.Events && runtime.Events.On) {
        runtime.Events.On('pdftools:files-dropped', (ev) => {
          const items = Array.isArray(ev) ? ev : (ev && ev.data);
          if (!Array.isArray(items) || items.length === 0) {
            setStatus('PDF 또는 PNG/JPG 이미지 파일만 추가할 수 있습니다.', 'err');
            return;
          }
          appendIncomingFiles(items);
        });
      }
    } catch {
      // Headless browser environment without Wails runtime
    }
  }

  function render() {
    document.querySelectorAll('.tab-btn').forEach((btn) => {
      btn.classList.toggle('active', btn.dataset.tab === state.activeTab);
    });
    renderFileList();
    renderOptions();
  }

  function init() {
    renderLicenseSummary();

    document.querySelectorAll('.tab-btn').forEach((btn) => {
      btn.onclick = () => {
        state.activeTab = btn.dataset.tab;
        render();
      };
    });

    document.getElementById('btn-about').onclick = openAboutModal;
    document.getElementById('btn-about-close-x').onclick = closeAboutModal;
    document.getElementById('btn-about-close-footer').onclick = closeAboutModal;
    document.getElementById('about-modal').onclick = (e) => {
      if (e.target && e.target.id === 'about-modal') closeAboutModal();
    };
    document.getElementById('btn-confirm-close-x').onclick = () => closeConfirmModal(false);
    document.getElementById('btn-confirm-cancel').onclick = () => closeConfirmModal(false);
    document.getElementById('btn-confirm-ok').onclick = () => closeConfirmModal(true);
    document.getElementById('confirm-modal').onclick = (e) => {
      if (e.target && e.target.id === 'confirm-modal') closeConfirmModal(false);
    };

    window.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        if (pendingConfirmResolve) {
          e.preventDefault();
          closeConfirmModal(false);
          return;
        }
        if (state.aboutOpen) {
          e.preventDefault();
          closeAboutModal();
        }
      }
    });

    document.getElementById('mcp-switch').onclick = () => {
      if (state.mcpBusy) return;
      const nextEnabled = !state.mcp.enabled;
      const parsed = parsePortInput();
      if (nextEnabled) {
        if (parsed === null) return;
        applyMCPConfig(true, parsed);
      } else {
        applyMCPConfig(false, parsed ?? (state.mcp.port || DEFAULT_MCP_PORT));
      }
    };

    const portInput = document.getElementById('mcp-port-input');
    portInput.oninput = (e) => {
      state.mcpPortInput = e.target.value;
      if (state.mcp.error) state.mcp.error = '';
      renderAboutModal();
    };
    portInput.onkeydown = (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        if (state.mcpBusy) return;
        const parsed = parsePortInput();
        if (parsed !== null) applyMCPConfig(state.mcp.enabled, parsed);
      }
    };
    document.getElementById('btn-mcp-apply').onclick = () => {
      if (state.mcpBusy) return;
      const parsed = parsePortInput();
      if (parsed !== null) applyMCPConfig(state.mcp.enabled, parsed);
    };

    document.getElementById('btn-mcp-copy').onclick = async () => {
      const { endpoint } = currentPreviewEndpoint();
      const btn = document.getElementById('btn-mcp-copy');
      const prevHtml = btn.innerHTML;
      try {
        await navigator.clipboard.writeText(endpoint);
        btn.innerHTML = '<svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="#10b981" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg>';
        setTimeout(() => { btn.innerHTML = prevHtml; }, 1600);
      } catch {
        // ignore clipboard unavailability
      }
    };

    document.getElementById('btn-lic-summary').onclick = () => {
      state.licenseMode = 'summary';
      renderAboutModal();
    };
    document.getElementById('btn-lic-full').onclick = () => {
      state.licenseMode = 'full';
      renderAboutModal();
      loadFullLicenses();
    };
    document.getElementById('btn-lic-copy').onclick = async () => {
      if (!state.licenseFullText) return;
      const btn = document.getElementById('btn-lic-copy');
      try {
        await navigator.clipboard.writeText(state.licenseFullText);
        btn.textContent = '복사됨';
        setTimeout(() => { btn.textContent = '복사'; }, 1600);
      } catch {
        // ignore clipboard unavailability
      }
    };

    document.getElementById('btn-select').onclick = async () => {
      let mode = 'pdf-single';
      if (state.activeTab === 'img2pdf') mode = 'image';
      else if (state.activeTab === 'merge') mode = 'pdf-multi';
      try {
        const items = await apiPost('/api/select-files', { mode });
        appendIncomingFiles(items);
      } catch (err) {
        setStatus(err && err.message ? err.message : String(err), 'err');
      }
    };

    document.getElementById('btn-sort-asc').onclick = () => sortActiveFiles('asc');
    document.getElementById('btn-sort-desc').onclick = () => sortActiveFiles('desc');

    document.getElementById('btn-clear').onclick = () => {
      if (state.activeTab === 'img2pdf') state.imageFiles = [];
      else state.pdfFiles = [];
      document.getElementById('pdf-password').value = '';
      setStatus('목록을 비웠습니다.');
      render();
    };

    document.getElementById('btn-unlock').onclick = async () => {
      if (state.pdfFiles.length === 0) return;
      const pw = document.getElementById('pdf-password').value || '';
      try {
        const updated = await apiPost('/api/inspect-pdf', {
          path: state.pdfFiles[0].path,
          password: pw,
        });
        state.pdfFiles[0] = updated;
        if (updated.wrong_password) {
          setStatus('비밀번호가 올바르지 않습니다. 다시 입력해 주세요.', 'err');
        } else if (updated.needs_password) {
          setStatus('암호가 걸린 PDF입니다. 비밀번호를 입력해 잠금 해제하세요.', 'err');
        } else if (updated.error) {
          setStatus(updated.error, 'err');
        } else {
          setStatus(`잠금 해제됨: ${updated.file_name} (${updated.page_count}페이지)`);
        }
        renderFileList();
      } catch (err) {
        setStatus(err && err.message ? err.message : String(err), 'err');
      }
    };

    document.getElementById('btn-reveal').onclick = async () => {
      if (!state.lastOutputPath) return;
      try {
        await apiPost('/api/reveal', { path: state.lastOutputPath });
      } catch (err) {
        setStatus(err && err.message ? err.message : '폴더를 열지 못했습니다.', 'err', state.lastOutputPath);
      }
    };

    // Prevent WebView2 from opening dropped PDFs directly; highlight drop-zone.
    window.addEventListener('dragover', (e) => e.preventDefault());
    window.addEventListener('drop', (e) => e.preventDefault());

    const dropZone = document.getElementById('drop-zone');
    if (dropZone) {
      dropZone.addEventListener('dragenter', (e) => {
        e.preventDefault();
        dropZone.classList.add('file-drop-target-active');
      });
      dropZone.addEventListener('dragover', (e) => {
        e.preventDefault();
        dropZone.classList.add('file-drop-target-active');
      });
      dropZone.addEventListener('dragleave', (e) => {
        if (!dropZone.contains(e.relatedTarget)) {
          dropZone.classList.remove('file-drop-target-active');
        }
      });
      dropZone.addEventListener('drop', (e) => {
        e.preventDefault();
        dropZone.classList.remove('file-drop-target-active');
      });
    }

    initWailsDropBridge();
    render();
  }

  window.addEventListener('DOMContentLoaded', init);
})();
