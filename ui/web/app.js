/* Copyright 2026 AnchorSeek Contributors | SPDX-License-Identifier: Apache-2.0 */
(function () {
  "use strict";

  const state = {
    mode: "PRO",
    incognito: false,
    providers: [],
    tree: [],
    collapsedGroups: {},
    activeClusterId: "",
    activeNodeId: "",
    focusedBranchNodeId: "",
    focusedBranchLabel: "",
    currentBlocks: [],
    currentCheckedSteps: [],
    syncListening: false,
    peerPollTimer: null,
    localSearchRaw: "",
    localFilterKeywords: [],
    dragPayload: null,
    orgContext: null,
    activeSearchAbort: null,
    trustedHubs: [],
    importedPackStates: {},
    selectedHubFilterId: "ALL",
    hubPackFilterQuery: "",
  };

  const el = (id) => document.getElementById(id);

  function esc(str) {
    return String(str == null ? "" : str)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function setStatusStrip(msg, opts = {}) {
    const strip = el("statusProgressStrip");
    const inner = el("statusProgressInner");
    if (!strip) return;
    if (opts.hidden) {
      strip.classList.add("hidden");
      strip.classList.remove("is-error");
      return;
    }
    strip.classList.remove("hidden");
    strip.classList.toggle("is-error", !!opts.isError);
    const target = inner || strip;
    target.innerHTML = "";
    const span = document.createElement("span");
    span.textContent = msg || "";
    target.appendChild(span);
    if (opts.cancellable && state.activeSearchAbort) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "status-abort-btn";
      btn.textContent = "⏹ 取消检索";
      btn.onclick = () => {
        if (state.activeSearchAbort) {
          state.activeSearchAbort.abort();
        }
      };
      target.appendChild(btn);
    }
  }

  async function apiJSON(url, opts = {}) {
    const res = await fetch(url, {
      headers: { "Content-Type": "application/json", ...(opts.headers || {}) },
      ...opts,
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || ("HTTP " + res.status));
    return data;
  }

  async function bootstrap() {
    bindEvents();
    await Promise.all([loadProviders(), loadTree(true)]);
  }

  async function loadProviders() {
    const list = await apiJSON("/api/providers");
    state.providers = list || [];
    renderTopProviderBar();
  }

  function renderTopProviderBar() {
    const box = el("providerCheckboxes");
    box.innerHTML = "";
    const visible = state.providers.filter((p) =>
      p.enabled || ["gemini", "qwen", "hunyuan", "glm_free"].includes(p.provider_id)
    ).slice(0, 5);

    visible.forEach((p) => {
      const lbl = document.createElement("label");
      lbl.className = "prov-chip";
      const chk = document.createElement("input");
      chk.type = "checkbox";
      chk.checked = !!p.enabled;
      chk.dataset.pid = p.provider_id;
      chk.addEventListener("change", () => {
        p.enabled = chk.checked;
      });
      const span = document.createElement("span");
      span.textContent = p.display_name.replace(/\s*\(.*?\)/, "").replace(/^智谱\s*/, "");
      lbl.appendChild(chk);
      lbl.appendChild(span);
      box.appendChild(lbl);
    });
  }

  function listAllActiveClustersFlat() {
    const list = [];
    (state.tree || []).forEach((grp) => {
      (grp.clusters || []).forEach((cw) => {
        list.push({
          id: cw.cluster.id,
          domain_group: grp.domain_group,
          title: cw.cluster.title,
          node_count: (cw.nodes || []).length,
        });
      });
    });
    return list;
  }

  function normalizeTreeData(rawTree) {
    if (!Array.isArray(rawTree)) return [];
    return rawTree.map((grp) => ({
      ...grp,
      clusters: Array.isArray(grp && grp.clusters)
        ? grp.clusters.map((cw) => ({
            ...cw,
            cluster: (cw && cw.cluster) || {},
            nodes: Array.isArray(cw && cw.nodes) ? cw.nodes : [],
          }))
        : [],
    }));
  }

  function findNodeInTree(nodeId) {
    for (const grp of state.tree || []) {
      for (const cw of grp.clusters || []) {
        for (const nd of cw.nodes || []) {
          if (nd.id === nodeId) {
            return { group: grp.domain_group, cluster: cw.cluster, node: nd };
          }
        }
      }
    }
    return null;
  }

  async function loadTree(openInitialShowcase, preferredClusterId, preferredNodeId) {
    const data = await apiJSON("/api/tree");
    state.tree = normalizeTreeData(data.tree);

    if (preferredNodeId) {
      const hit = findNodeInTree(preferredNodeId);
      if (hit) {
        selectNode(hit.cluster.id, hit.node);
        return;
      }
    }
    if (preferredClusterId) {
      for (const grp of state.tree) {
        for (const cw of grp.clusters) {
          if (cw.cluster.id === preferredClusterId) {
            if (cw.nodes.length > 0) {
              selectNode(cw.cluster.id, cw.nodes[cw.nodes.length - 1]);
            } else {
              selectEmptyCluster(cw.cluster, grp.domain_group);
            }
            return;
          }
        }
      }
    }

    if (state.activeNodeId && !findNodeInTree(state.activeNodeId)) {
      state.activeNodeId = "";
      state.activeClusterId = "";
    }

    renderSidebarTree();

    if ((openInitialShowcase || !state.activeNodeId) && state.tree.length > 0 && !state.activeNodeId) {
      let targetNode = null;
      let targetCluster = null;
      for (const grp of state.tree) {
        for (const cw of grp.clusters) {
          for (const nd of cw.nodes) {
            if (nd.chapter_title.includes("CraftAStore")) {
              targetNode = nd;
              targetCluster = cw.cluster;
              break;
            }
          }
        }
      }
      if (!targetNode) {
        for (const grp of state.tree) {
          for (const cw of grp.clusters || []) {
            if (Array.isArray(cw.nodes) && cw.nodes.length > 0) {
              targetCluster = cw.cluster;
              targetNode = cw.nodes[0];
              break;
            }
          }
          if (targetNode) break;
        }
      }
      if (targetNode && targetCluster) {
        selectNode(targetCluster.id, targetNode);
      } else if (state.tree[0] && state.tree[0].clusters && state.tree[0].clusters[0]) {
        selectEmptyCluster(state.tree[0].clusters[0].cluster, state.tree[0].domain_group);
      }
    }
  }

  // Full-text 0-Token local library index builder across titles, entities, and all NDJSON block payloads
  function extractNodeSearchCorpus(domainGroup, cluster, node) {
    const entsText = (cluster.entities || [])
      .map((e) => `${e.name || ""} ${e.memo || ""} ${e.url || ""}`)
      .join(" ");
    const headerText = `${domainGroup || ""} ${cluster.title || ""} ${node.chapter_title || ""} ${node.raw_query || ""} ${node.refined_query || ""} ${entsText}`;

    const bodyParts = [];
    (node.blocks || []).forEach((blk) => {
      if (!blk) return;
      if (blk.block === "quick_verdict") {
        if (blk.title) bodyParts.push(blk.title);
        if (blk.summary) bodyParts.push(blk.summary);
        (blk.facts || []).forEach((f) => bodyParts.push(`${f.k || ""}: ${f.v || ""}`));
      } else if (blk.block === "comparison_matrix") {
        if (blk.title) bodyParts.push(blk.title);
        if (Array.isArray(blk.cols)) bodyParts.push(blk.cols.join(" "));
        (blk.rows || []).forEach((r) => {
          if (r.entity) bodyParts.push(r.entity);
          if (r.url) bodyParts.push(safeDecodePercentRuns(r.url));
          if (r.cells && typeof r.cells === "object") {
            Object.keys(r.cells).forEach((k) => {
              const c = r.cells[k];
              if (c && typeof c === "object") {
                if (c.val) bodyParts.push(safeDecodePercentRuns(String(c.val)));
                (c.diff || []).forEach((d) => bodyParts.push(`${d.m || ""} ${d.v || ""} ${d.quote || ""}`));
              } else if (c != null) {
                bodyParts.push(String(c));
              }
            });
          }
        });
      } else if (blk.block === "step_playbook") {
        if (blk.title) bodyParts.push(blk.title);
        (blk.steps || []).forEach((st) => {
          bodyParts.push(`${st.name || ""} ${st.act || ""} ${(st.params || []).join(" ")}`);
        });
        (blk.pitfalls || []).forEach((pf) => {
          bodyParts.push(`${pf.q || ""} ${pf.a || ""}`);
        });
      } else if (blk.block === "sources") {
        (blk.items || []).forEach((it) => {
          bodyParts.push(`${it.title || ""} ${it.domain || ""} ${safeDecodePercentRuns(it.url || "")}`);
        });
      }
    });

    const bodyText = bodyParts.join(" · ");
    return {
      fullLower: (headerText + " " + bodyText).toLowerCase(),
      deepText: (node.raw_query ? node.raw_query + " · " : "") + entsText + " · " + bodyText,
    };
  }

  function extractSnippetForDeepMatch(node, deepText, keywords) {
    const titleLower = String(node.chapter_title || "").toLowerCase();
    const missingFromTitle = keywords.filter((kw) => !titleLower.includes(kw));
    if (missingFromTitle.length === 0) return "";
    const targetKw = missingFromTitle[0];
    const lowerDeep = deepText.toLowerCase();
    const idx = lowerDeep.indexOf(targetKw);
    if (idx < 0) return "";
    const start = Math.max(0, idx - 12);
    const end = Math.min(deepText.length, idx + targetKw.length + 24);
    let slice = deepText.slice(start, end).replace(/\s+/g, " ").trim();
    if (start > 0) slice = "…" + slice;
    if (end < deepText.length) slice = slice + "…";
    return slice;
  }

  function attachClusterDropZone(domEl, targetCluster, targetGroup) {
    domEl.addEventListener("dragover", (ev) => {
      if (!state.dragPayload) return;
      if (state.dragPayload.kind === "cluster" && state.dragPayload.clusterId === targetCluster.id) return;
      if (state.dragPayload.kind === "node" && state.dragPayload.sourceClusterId === targetCluster.id) return;
      ev.preventDefault();
      ev.stopPropagation();
      ev.dataTransfer.dropEffect = "move";
      domEl.classList.add("drag-over-target");
    });

    domEl.addEventListener("dragleave", () => {
      domEl.classList.remove("drag-over-target");
    });

    domEl.addEventListener("drop", async (ev) => {
      domEl.classList.remove("drag-over-target");
      const payload = state.dragPayload;
      state.dragPayload = null;
      if (!payload) return;
      ev.preventDefault();
      ev.stopPropagation();

      if (payload.kind === "node" && payload.sourceClusterId !== targetCluster.id) {
        try {
          await apiJSON("/api/node/move", {
            method: "POST",
            body: JSON.stringify({
              node_id: payload.nodeId,
              target_cluster_id: targetCluster.id,
            }),
          });
          setStatusStrip(`✓ 已将「${payload.title}」移入「${targetGroup} · ${targetCluster.title}」`);
          setTimeout(() => setStatusStrip("", { hidden: true }), 2600);
          await loadTree(false, targetCluster.id, payload.nodeId);
        } catch (err) {
          setStatusStrip("移动失败：" + err.message, { isError: true });
        }
      } else if (payload.kind === "cluster" && payload.clusterId !== targetCluster.id) {
        openOrganizeModal({
          mode: "merge-cluster",
          sourceClusterId: payload.clusterId,
          sourceLabel: `${payload.domainGroup} · ${payload.title}`,
          preselectTargetId: targetCluster.id,
        });
      }
    });
  }

  function makeMoreBtn(titleText, onClickFn) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "tree-more-btn";
    btn.textContent = "⋯";
    btn.title = titleText;
    btn.addEventListener("click", (ev) => {
      ev.stopPropagation();
      onClickFn(ev, btn);
    });
    return btn;
  }

  function renderSidebarTree() {
    const nav = el("clusterTree");
    nav.innerHTML = "";
    const kws = state.localFilterKeywords;
    const isFiltering = kws.length > 0;
    const countBadge = el("localSearchCount");
    const clearBtn = el("btnClearLocalSearch");
    if (clearBtn) clearBtn.classList.toggle("hidden", !state.localSearchRaw);

    if (!state.tree.length) {
      if (countBadge) countBadge.classList.add("hidden");
      nav.innerHTML = '<div style="padding:14px;color:#64748B;font-size:12.5px;">暂无历史意图簇。直接输入问题检索，或点击上方「+新建 / 导入 / 冷启动」。</div>';
      return;
    }

    let totalMatchedNodes = 0;

    state.tree.forEach((grp) => {
      // Filter clusters/nodes when local library search is active
      const filteredClusters = [];
      grp.clusters.forEach((cw) => {
        if (!isFiltering) {
          filteredClusters.push({ cluster: cw.cluster, nodes: cw.nodes, snippets: {} });
          return;
        }
        const matchedNodes = [];
        const snippets = {};
        cw.nodes.forEach((nd) => {
          const corpus = extractNodeSearchCorpus(grp.domain_group, cw.cluster, nd);
          if (kws.every((kw) => corpus.fullLower.includes(kw))) {
            matchedNodes.push(nd);
            snippets[nd.id] = extractSnippetForDeepMatch(nd, corpus.deepText, kws);
          }
        });
        if (matchedNodes.length > 0) {
          totalMatchedNodes += matchedNodes.length;
          filteredClusters.push({ cluster: cw.cluster, nodes: matchedNodes, snippets });
        }
      });

      if (isFiltering && filteredClusters.length === 0) {
        return;
      }

      const gWrap = document.createElement("div");
      gWrap.className = "domain-group-block";
      const isCollapsed = isFiltering ? false : !!state.collapsedGroups[grp.domain_group];
      const groupNodeCount = isFiltering
        ? filteredClusters.reduce((acc, c) => acc + c.nodes.length, 0)
        : grp.total_nodes;

      const head = document.createElement("div");
      head.className = "domain-group-head";
      const headLabel = document.createElement("div");
      headLabel.style.cssText = "display:flex;align-items:center;gap:6px;flex:1;min-width:0;overflow:hidden;";
      headLabel.innerHTML = `<span>${isCollapsed ? "▸" : "▾"}</span><span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${esc(grp.domain_group)}</span><span class="domain-count">(${groupNodeCount})</span>`;
      head.appendChild(headLabel);

      if (grp.clusters.length === 1) {
        const singleCluster = grp.clusters[0].cluster;
        head.draggable = true;
        head.addEventListener("dragstart", (ev) => {
          state.dragPayload = {
            kind: "cluster",
            clusterId: singleCluster.id,
            domainGroup: grp.domain_group,
            title: singleCluster.title,
          };
          head.classList.add("dragging-item");
          ev.dataTransfer.effectAllowed = "move";
          ev.dataTransfer.setData("text/plain", singleCluster.id);
        });
        head.addEventListener("dragend", () => {
          head.classList.remove("dragging-item");
          state.dragPayload = null;
        });
        attachClusterDropZone(head, singleCluster, grp.domain_group);

        head.appendChild(makeMoreBtn("合并、重命名或管理此意图簇", (ev, btn) => {
          showClusterContextMenu(btn, grp.domain_group, singleCluster);
        }));
      } else {
        head.appendChild(makeMoreBtn("重命名此一级分类", (ev, btn) => {
          showDomainGroupContextMenu(btn, grp.domain_group);
        }));
      }

      head.addEventListener("click", () => {
        if (isFiltering) return;
        state.collapsedGroups[grp.domain_group] = !isCollapsed;
        renderSidebarTree();
      });
      gWrap.appendChild(head);

      if (!isCollapsed) {
        filteredClusters.forEach((cw) => {
          if (grp.clusters.length > 1 || cw.cluster.origin === "imported") {
            const sub = document.createElement("div");
            sub.className = "cluster-subhead";
            sub.draggable = true;
            sub.innerHTML = `<span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;flex:1;">${esc(cw.cluster.title)}</span>${cw.cluster.origin === "imported" ? '<span class="imported-tag" style="margin-right:4px;">导入</span>' : ""}`;
            sub.addEventListener("dragstart", (ev) => {
              state.dragPayload = {
                kind: "cluster",
                clusterId: cw.cluster.id,
                domainGroup: grp.domain_group,
                title: cw.cluster.title,
              };
              sub.classList.add("dragging-item");
              ev.dataTransfer.effectAllowed = "move";
              ev.dataTransfer.setData("text/plain", cw.cluster.id);
            });
            sub.addEventListener("dragend", () => {
              sub.classList.remove("dragging-item");
              state.dragPayload = null;
            });
            attachClusterDropZone(sub, cw.cluster, grp.domain_group);

            sub.appendChild(makeMoreBtn("合并、重命名或删除此子课题", (ev, btn) => {
              showClusterContextMenu(btn, grp.domain_group, cw.cluster);
            }));
            gWrap.appendChild(sub);
          }

          const ul = document.createElement("ul");
          ul.className = "tree-node-list";
          let chapterIdx = 0;

          cw.nodes.forEach((nd) => {
            const isBranch = nd.role === "BRANCH" || !!nd.parent_node_id;
            if (!isBranch) chapterIdx++;
            const li = document.createElement("li");
            li.className = "tree-node-item" + (isBranch ? " is-branch" : "") + (nd.id === state.activeNodeId ? " active" : "");
            li.draggable = true;

            li.addEventListener("dragstart", (ev) => {
              ev.stopPropagation();
              state.dragPayload = {
                kind: "node",
                nodeId: nd.id,
                sourceClusterId: cw.cluster.id,
                title: nd.chapter_title,
              };
              li.classList.add("dragging-item");
              ev.dataTransfer.effectAllowed = "move";
              ev.dataTransfer.setData("text/plain", nd.id);
            });
            li.addEventListener("dragend", () => {
              li.classList.remove("dragging-item");
              state.dragPayload = null;
            });
            attachClusterDropZone(li, cw.cluster, grp.domain_group);

            const numSpan = document.createElement("span");
            numSpan.className = "node-step-num";
            numSpan.textContent = isBranch ? "└" : String(chapterIdx).padStart(2, "0");

            const mainCol = document.createElement("div");
            mainCol.className = "node-main-col";

            const titleSpan = document.createElement("span");
            titleSpan.className = "node-title-text";
            titleSpan.textContent = nd.chapter_title;
            titleSpan.title = nd.step_note || nd.raw_query || nd.chapter_title;
            mainCol.appendChild(titleSpan);

            const snippet = cw.snippets && cw.snippets[nd.id];
            if (snippet) {
              const snDiv = document.createElement("div");
              snDiv.className = "local-hit-snippet";
              snDiv.textContent = "↳ " + snippet;
              snDiv.title = snippet;
              mainCol.appendChild(snDiv);
            }

            const moreBtn = makeMoreBtn("重命名、复制/导出 Markdown、移动或删除此条目", (ev, btn) => {
              showNodeContextMenu(btn, grp.domain_group, cw.cluster, nd);
            });

            li.appendChild(numSpan);
            li.appendChild(mainCol);
            li.appendChild(moreBtn);
            li.addEventListener("click", () => selectNode(cw.cluster.id, nd));
            li.addEventListener("dblclick", (ev) => {
              ev.stopPropagation();
              openOrganizeModal({
                mode: "rename-node",
                nodeId: nd.id,
                nodeTitle: nd.chapter_title,
                clusterId: cw.cluster.id,
              });
            });
            ul.appendChild(li);
          });
          if (!isFiltering && cw.nodes.length === 0) {
            const emptyLi = document.createElement("li");
            const isSelEmpty = cw.cluster.id === state.activeClusterId && !state.activeNodeId;
            emptyLi.className = "tree-node-item" + (isSelEmpty ? " active" : "");
            emptyLi.innerHTML = `<span class="node-step-num">└</span><div class="node-main-col"><span class="node-title-text" style="color:#64748B;">空白分类 · 拖入条目或直接检索</span></div>`;
            attachClusterDropZone(emptyLi, cw.cluster, grp.domain_group);
            emptyLi.addEventListener("click", () => selectEmptyCluster(cw.cluster, grp.domain_group));
            ul.appendChild(emptyLi);
          }
          gWrap.appendChild(ul);
        });
      }
      nav.appendChild(gWrap);
    });

    if (isFiltering) {
      if (countBadge) {
        countBadge.textContent = `${totalMatchedNodes} 条`;
        countBadge.classList.remove("hidden");
      }
      if (totalMatchedNodes === 0) {
        nav.innerHTML = `<div style="padding:14px;color:#64748B;font-size:12.5px;">本地意图库未匹配到含「${esc(state.localSearchRaw)}」的卡片或步骤。按回车可在顶栏发起全网检索。</div>`;
      }
    } else if (countBadge) {
      countBadge.classList.add("hidden");
    }
  }

  // Context Menu & Organize Modal Controllers
  function hideTreeMenu() {
    const m = el("treeActionMenu");
    if (m) m.classList.add("hidden");
  }

  function openTreeMenuAt(anchorBtn, items) {
    const menu = el("treeActionMenu");
    menu.innerHTML = "";
    items.forEach((it) => {
      if (it.disabled) return;
      const b = document.createElement("button");
      b.type = "button";
      b.className = "tree-menu-item" + (it.danger ? " danger" : "");
      b.textContent = it.label;
      b.addEventListener("click", (ev) => {
        ev.stopPropagation();
        hideTreeMenu();
        it.onClick();
      });
      menu.appendChild(b);
    });
    menu.classList.remove("hidden");
    const r = anchorBtn.getBoundingClientRect();
    const top = Math.min(window.innerHeight - menu.offsetHeight - 12, r.bottom + 4);
    const left = Math.max(8, Math.min(window.innerWidth - menu.offsetWidth - 12, r.left));
    menu.style.top = top + "px";
    menu.style.left = left + "px";
  }

  function showDomainGroupContextMenu(anchorBtn, domainGroup) {
    openTreeMenuAt(anchorBtn, [
      {
        label: "＋ 在此分类下新建子课题…",
        onClick: () => openOrganizeModal({ mode: "create-cluster", domainGroup }),
      },
      {
        label: "✎ 批量重命名此分类…",
        onClick: () => openOrganizeModal({ mode: "rename-group", oldGroup: domainGroup }),
      },
    ]);
  }

  function showClusterContextMenu(anchorBtn, domainGroup, cluster) {
    const others = listAllActiveClustersFlat().filter((c) => c.id !== cluster.id);
    openTreeMenuAt(anchorBtn, [
      {
        label: "⇄ 并入其他课题…",
        disabled: others.length === 0,
        onClick: () => openOrganizeModal({
          mode: "merge-cluster",
          sourceClusterId: cluster.id,
          sourceLabel: `${domainGroup} · ${cluster.title}`,
        }),
      },
      {
        label: "✎ 重命名分类 / 课题…",
        onClick: () => openOrganizeModal({
          mode: "rename-cluster",
          clusterId: cluster.id,
          domainGroup,
          title: cluster.title,
        }),
      },
      {
        label: "📋 复制整簇 Markdown",
        onClick: () => copyClusterMarkdownByID(cluster.id, `${domainGroup} · ${cluster.title}`),
      },
      {
        label: "📝 导出此簇 Markdown (.md)",
        onClick: () => exportMarkdownByParams({ clusterId: cluster.id }),
      },
      {
        label: "📄 导出此簇双魂 PDF",
        onClick: () => {
          state.activeClusterId = cluster.id;
          exportDualSoulPDF();
        },
      },
      {
        label: "🗑 删除整簇",
        danger: true,
        onClick: async () => {
          if (!confirm(`确定将「${domainGroup} · ${cluster.title}」整簇移入回收墓碑吗？`)) return;
          await apiJSON("/api/cluster/delete", {
            method: "POST",
            body: JSON.stringify({ cluster_id: cluster.id }),
          });
          if (state.activeClusterId === cluster.id) {
            state.activeClusterId = "";
            state.activeNodeId = "";
          }
          await loadTree(true);
        },
      },
    ]);
  }

  function showNodeContextMenu(anchorBtn, domainGroup, cluster, node) {
    const others = listAllActiveClustersFlat().filter((c) => c.id !== cluster.id);
    openTreeMenuAt(anchorBtn, [
      {
        label: "✎ 重命名此条目…",
        onClick: () => openOrganizeModal({
          mode: "rename-node",
          nodeId: node.id,
          nodeTitle: node.chapter_title,
          clusterId: cluster.id,
        }),
      },
      {
        label: "📋 复制此条 Markdown",
        onClick: () => copyNodeMarkdownByID(node, domainGroup, cluster.title),
      },
      {
        label: "📝 导出此条 Markdown (.md)",
        onClick: () => exportMarkdownByParams({ nodeId: node.id }),
      },
      {
        label: "⇥ 移动到其他课题…",
        disabled: others.length === 0,
        onClick: () => openOrganizeModal({
          mode: "move-node",
          nodeId: node.id,
          nodeTitle: node.chapter_title,
          sourceClusterId: cluster.id,
        }),
      },
      {
        label: "⑂ 拆出为并列 / 独立新课题…",
        onClick: () => openOrganizeModal({
          mode: "split-node",
          nodeId: node.id,
          domainGroup,
          nodeTitle: node.chapter_title,
        }),
      },
      {
        label: "🗑 删除此条目",
        danger: true,
        onClick: async () => {
          await apiJSON("/api/node/delete", {
            method: "POST",
            body: JSON.stringify({ node_id: node.id }),
          });
          if (state.activeNodeId === node.id) state.activeNodeId = "";
          await loadTree(true);
        },
      },
    ]);
  }

  function populateGroupSuggestions() {
    const dl = el("orgGroupSuggestions");
    if (!dl) return;
    dl.innerHTML = (state.tree || [])
      .map((g) => `<option value="${esc(g.domain_group)}"></option>`)
      .join("");
  }

  function openOrganizeModal(ctx) {
    state.orgContext = ctx;
    populateGroupSuggestions();

    const titleEl = el("orgModalTitle");
    const descEl = el("orgModalDesc");
    const targetRow = el("orgTargetRow");
    const groupRow = el("orgGroupRow");
    const titleRow = el("orgTitleRow");
    const selectEl = el("orgTargetClusterSelect");
    const groupInp = el("orgNewGroupInput");
    const titleInp = el("orgNewTitleInput");
    const titleLbl = titleRow ? titleRow.querySelector("label") : null;
    if (titleLbl) titleLbl.textContent = "二级课题名";
    titleInp.placeholder = "例如：财报与投资对比 / 女武神玛莲妮亚";

    targetRow.classList.add("hidden");
    groupRow.classList.add("hidden");
    titleRow.classList.add("hidden");

    if (ctx.mode === "merge-cluster") {
      titleEl.textContent = "合并意图课题（无损并集实体记忆）";
      descEl.textContent = `将「${ctx.sourceLabel}」的所有章节与已知实体无损并入下方目标课题（可顺手修改合并后的总分类与课题名）：`;
      const candidates = listAllActiveClustersFlat().filter((c) => c.id !== ctx.sourceClusterId);
      selectEl.innerHTML = candidates
        .map((c) => `<option value="${esc(c.id)}">${esc(c.domain_group)} · ${esc(c.title)} (${c.node_count})</option>`)
        .join("");
      if (ctx.preselectTargetId) {
        selectEl.value = ctx.preselectTargetId;
      }
      const syncMergeFields = () => {
        const picked = candidates.find((c) => c.id === selectEl.value) || candidates[0];
        if (picked) {
          groupInp.value = picked.domain_group;
          titleInp.value = picked.title;
        }
      };
      selectEl.onchange = syncMergeFields;
      syncMergeFields();
      targetRow.classList.remove("hidden");
      groupRow.classList.remove("hidden");
      titleRow.classList.remove("hidden");
    } else if (ctx.mode === "move-node") {
      titleEl.textContent = "移动条目至其他课题";
      descEl.textContent = `将「${ctx.nodeTitle}」（含其名下所有排障子分支）移入目标课题末尾：`;
      const candidates = listAllActiveClustersFlat().filter((c) => c.id !== ctx.sourceClusterId);
      selectEl.innerHTML = candidates
        .map((c) => `<option value="${esc(c.id)}">${esc(c.domain_group)} · ${esc(c.title)} (${c.node_count})</option>`)
        .join("");
      targetRow.classList.remove("hidden");
    } else if (ctx.mode === "split-node") {
      titleEl.textContent = "拆出为并列 / 独立新课题";
      descEl.textContent = "保持同一一级分类可拆为并列子课题，或输入新分类名独立建组：";
      groupInp.value = ctx.domainGroup || "";
      titleInp.value = ctx.nodeTitle || "";
      groupRow.classList.remove("hidden");
      titleRow.classList.remove("hidden");
    } else if (ctx.mode === "rename-cluster") {
      titleEl.textContent = "重命名分类与课题";
      descEl.textContent = "纯本地 0-Token 修改所属一级分类与二级课题名（局域网同步自动生效）：";
      groupInp.value = ctx.domainGroup || "";
      titleInp.value = ctx.title || "";
      groupRow.classList.remove("hidden");
      titleRow.classList.remove("hidden");
    } else if (ctx.mode === "rename-group") {
      titleEl.textContent = "批量重命名一级分类";
      descEl.textContent = `修改「${ctx.oldGroup}」下所有子课题的一级分类名称：`;
      groupInp.value = ctx.oldGroup || "";
      groupRow.classList.remove("hidden");
    } else if (ctx.mode === "create-cluster") {
      titleEl.textContent = "新建本地意图分类（0 Token）";
      descEl.textContent = "秒建空白意图目录（二级课题名可留空）；创建后可直接将其他条目拖入，或在顶栏检索归入（也可在搜索框直接输入“意图 个人健康”）：";
      groupInp.value = ctx.domainGroup || "";
      titleInp.value = "";
      groupRow.classList.remove("hidden");
      titleRow.classList.remove("hidden");
    } else if (ctx.mode === "rename-node") {
      titleEl.textContent = "重命名条目（0 Token）";
      descEl.textContent = "纯本地修改左侧目录中的条目标题（提示：双击左侧任意条目亦可快速改名，局域网同步自动生效）：";
      if (titleLbl) titleLbl.textContent = "条目标题";
      titleInp.placeholder = "输入清晰好找的条目标题...";
      titleInp.value = ctx.nodeTitle || "";
      titleRow.classList.remove("hidden");
    }

    el("modalOrganize").classList.remove("hidden");
    setTimeout(() => {
      if (ctx.mode === "create-cluster") {
        (ctx.domainGroup ? titleInp : groupInp).focus();
      } else if (ctx.mode === "rename-node") {
        titleInp.focus();
        titleInp.select();
      }
    }, 30);
  }

  function selectEmptyCluster(cluster, domainGroup) {
    hidePopover();
    hideTreeMenu();
    setStatusStrip("", { hidden: true });
    const grp = domainGroup || cluster.domain_group || "";
    state.collapsedGroups[grp] = false;
    state.activeClusterId = cluster.id;
    state.activeNodeId = "";
    state.focusedBranchNodeId = "";
    state.focusedBranchLabel = "";
    state.currentBlocks = [];
    state.currentCheckedSteps = [];
    updateFocusPill();
    renderSidebarTree();

    const inp = el("searchInput");
    inp.value = "";
    inp.placeholder = `在「${grp}」下输入具体问题检索（例如：【${grp}】具体症状或方案），或从左侧拖入已有条目...`;

    const label = (cluster.title && cluster.title.toLowerCase() !== grp.toLowerCase())
      ? `${grp} · ${cluster.title}`
      : grp;
    const canvas = el("resultCanvas");
    canvas.innerHTML = `
      <section class="pure-card" style="border-color:#A7F3D0;background:#F0FDF4;">
        <div class="card-kicker"><span style="color:#065F46;">📁 本地空白意图分类已就绪（0 Token · 零占位废卡）</span></div>
        <div class="verdict-summary" style="color:#064E3B;font-size:15px;">当前意图分类：「${esc(label)}」</div>
        <div class="facts-chips" style="margin-top:10px;">
          <div class="fact-chip"><strong>整理已有条目:</strong><span>直接按住左侧其他分类下放错的条目拖到「${esc(grp)}」上（或点条目右侧 ⋯ → 移动到其他课题…）</span></div>
          <div class="fact-chip"><strong>在此分类下检索:</strong><span>直接在上方搜索框输入具体事实问题（亦可加前缀如「【${esc(grp)}】具体问题」），结果将自动归入此分类且不留空白子目录</span></div>
          <div class="fact-chip"><strong>快捷口令:</strong><span>后续也可随时点击左侧「+新建」，或在搜索框直接输入「意图 分类名」0 Token 秒建新分类</span></div>
        </div>
      </section>
    `;
    el("footerSources").textContent = "来源参考：本地 SQLite 0-Token 意图目录";
  }

  function selectNode(clusterId, node) {
    hidePopover();
    hideTreeMenu();
    setStatusStrip("", { hidden: true });
    state.activeClusterId = clusterId;
    state.activeNodeId = node.id;
    state.focusedBranchNodeId = "";
    state.focusedBranchLabel = "";
    updateFocusPill();

    state.currentBlocks = node.blocks || [];
    state.currentCheckedSteps = node.checked_steps || [];
    el("searchInput").value = node.raw_query || node.chapter_title || "";
    renderSidebarTree();
    renderBlocksToCanvas(state.currentBlocks);
  }

  function setBranchFocus(nodeId, stepLabel) {
    state.focusedBranchNodeId = nodeId;
    state.focusedBranchLabel = stepLabel;
    updateFocusPill();
    const inp = el("searchInput");
    inp.value = "";
    inp.placeholder = `在「${stepLabel}」下追问异常或排障（例如：为什么我的白面具npc不见了？）`;
    inp.focus();
  }

  function updateFocusPill() {
    const pill = el("focusContextPill");
    if (!state.focusedBranchNodeId) {
      pill.classList.add("hidden");
      el("searchInput").placeholder = "检索真实方案、价格对比、游戏攻略或步骤...";
      return;
    }
    pill.classList.remove("hidden");
    pill.innerHTML = `<span>↳ 定点排障：${esc(state.focusedBranchLabel)}</span><button type="button" id="btnClearFocus" style="border:none;background:none;cursor:pointer;color:#065F46;font-weight:700;">×</button>`;
    el("btnClearFocus").onclick = () => {
      state.focusedBranchNodeId = "";
      state.focusedBranchLabel = "";
      updateFocusPill();
    };
  }

  // Safe DOM TreeWalker highlighter: strictly touches Node.TEXT_NODE inside resultCanvas
  // without ever touching HTML attributes (href/title) or risking innerHTML regex XSS!
  function applySafeDOMHighlight(rootEl, keywords) {
    if (!rootEl || !Array.isArray(keywords) || keywords.length === 0) return;
    const valid = keywords.filter((k) => k && k.length > 0);
    if (!valid.length) return;

    const escaped = valid
      .slice()
      .sort((a, b) => b.length - a.length)
      .map((k) => k.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
    const regex = new RegExp(`(${escaped.join("|")})`, "gi");

    const walker = document.createTreeWalker(rootEl, NodeFilter.SHOW_TEXT, {
      acceptNode(node) {
        if (!node.nodeValue || !node.nodeValue.trim()) return NodeFilter.FILTER_SKIP;
        const p = node.parentElement;
        if (!p) return NodeFilter.FILTER_SKIP;
        const tag = p.tagName;
        if (tag === "SCRIPT" || tag === "STYLE" || tag === "MARK") return NodeFilter.FILTER_REJECT;
        return regex.test(node.nodeValue) ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP;
      },
    });

    const matchedTextNodes = [];
    let cur;
    while ((cur = walker.nextNode())) {
      matchedTextNodes.push(cur);
    }

    let firstMark = null;
    matchedTextNodes.forEach((textNode) => {
      const text = textNode.nodeValue;
      regex.lastIndex = 0;
      const frag = document.createDocumentFragment();
      let lastIdx = 0;
      let m;
      while ((m = regex.exec(text)) !== null) {
        if (m.index > lastIdx) {
          frag.appendChild(document.createTextNode(text.slice(lastIdx, m.index)));
        }
        const mark = document.createElement("mark");
        mark.className = "local-hit-mark";
        mark.textContent = m[0];
        if (!firstMark) firstMark = mark;
        frag.appendChild(mark);
        lastIdx = m.index + m[0].length;
        if (m[0].length === 0) regex.lastIndex++;
      }
      if (lastIdx < text.length) {
        frag.appendChild(document.createTextNode(text.slice(lastIdx)));
      }
      if (textNode.parentNode) {
        textNode.parentNode.replaceChild(frag, textNode);
      }
    });

    if (firstMark) {
      firstMark.scrollIntoView({ block: "nearest", behavior: "smooth" });
    }
  }

  function renderBlocksToCanvas(blocks) {
    const canvas = el("resultCanvas");
    canvas.innerHTML = "";
    let sourcesList = [];

    const sourceById = {};
    blocks.forEach((b) => {
      if (b.block === "sources" && Array.isArray(b.items)) {
        sourcesList = b.items;
        b.items.forEach((it) => { sourceById[it.id] = it; });
      }
    });

    blocks.forEach((blk) => {
      switch (blk.block) {
        case "anchor_banner":
          canvas.appendChild(buildAnchorBannerDOM(blk));
          break;
        case "quick_verdict":
          canvas.appendChild(buildQuickVerdictDOM(blk, sourceById, sourcesList));
          break;
        case "comparison_matrix":
          canvas.appendChild(buildComparisonMatrixDOM(blk, sourceById));
          break;
        case "step_playbook":
          canvas.appendChild(buildStepPlaybookDOM(blk));
          break;
      }
    });

    renderFooterSources(sourcesList);
    if (state.localFilterKeywords.length > 0) {
      applySafeDOMHighlight(canvas, state.localFilterKeywords);
    }
  }

  function buildAnchorBannerDOM(blk) {
    const div = document.createElement("div");
    const isWarn = !!blk.offline_warning;
    div.className = "anchor-banner" + (isWarn ? " offline-warn" : "");
    const text = isWarn
      ? blk.offline_warning
      : (blk.reason || `已关联历史锚点「${(blk.inherited_entities || []).join(", ")}」`);
    let timeoutNote = "";
    if (blk.timed_out_models && blk.timed_out_models.length) {
      const joined = blk.timed_out_models.join("；");
      const alreadyDetailed = blk.timed_out_models.some((s) => /\s|HTTP|未配|密钥|插件|超时/.test(s));
      timeoutNote = alreadyDetailed ? ` · (${joined} 未计入)` : ` · (${joined} 超时未计入)`;
    }

    div.innerHTML = `
      <div class="banner-left">
        <span>⚓</span>
        <span>${esc(text + timeoutNote)}</span>
      </div>
      ${!isWarn ? '<button type="button" class="unlink-btn">× 解除关联</button>' : ""}
    `;
    const btn = div.querySelector(".unlink-btn");
    if (btn) {
      btn.addEventListener("click", () => {
        const q = blk.raw_q || el("searchInput").value;
        if (q) triggerSearch(q, { detachAnchor: true });
      });
    }
    return div;
  }

  function buildQuickVerdictDOM(blk, sourceById, allSources) {
    const card = document.createElement("section");
    card.className = "pure-card";

    let primaryDomain = "";
    let primaryURL = "";
    if (blk.facts && blk.facts.length && blk.facts[0].sids && blk.facts[0].sids[0]) {
      const s = sourceById[blk.facts[0].sids[0]];
      if (s) { primaryDomain = s.domain || extractShortHost(s.url); primaryURL = s.url; }
    }
    if (!primaryDomain && allSources.length > 0) {
      primaryDomain = allSources[0].domain || extractShortHost(allSources[0].url);
      primaryURL = allSources[0].url;
    }

    let factsHTML = "";
    if (Array.isArray(blk.facts) && blk.facts.length > 0) {
      const chips = blk.facts
        .filter((f) => f.v && f.v !== primaryDomain)
        .map((f) => `<div class="fact-chip"><strong>${esc(f.k)}:</strong><span>${esc(safeDecodePercentRuns(f.v))}</span></div>`)
        .join("");
      if (chips) factsHTML = `<div class="facts-chips">${chips}</div>`;
    }

    card.innerHTML = `
      <div class="card-kicker"><span>📌 ${esc(blk.title || "核心定论")}</span></div>
      <div class="verdict-row">
        <div class="verdict-summary">${esc(blk.summary)}</div>
        ${primaryDomain ? `<a class="domain-pill" href="${esc(primaryURL)}" title="${esc(safeDecodePercentRuns(primaryURL))}" target="_blank" rel="noopener noreferrer">${esc(primaryDomain)}</a>` : ""}
      </div>
      ${factsHTML}
    `;
    if (state.activeNodeId && String(blk.summary || "").includes("为意图分类标签")) {
      const cleanBar = document.createElement("div");
      cleanBar.style.cssText = "margin-top:12px;padding-top:10px;border-top:1px dashed #E2E8F0;display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;";
      cleanBar.innerHTML = `<span style="font-size:12px;color:#64748B;">提示：这是旧版直接搜索分类名产生的占位条目（v1.1.2 起支持点左侧「+新建」或搜「意图 分类名」0 Token 建分类）。</span><button type="button" class="action-btn" style="height:28px;font-size:12px;color:#DC2626;border-color:#FECACA;background:#FEF2F2;">🗑 清理此占位条目（保留当前分类）</button>`;
      cleanBar.querySelector("button").onclick = async () => {
        const hit = findNodeInTree(state.activeNodeId);
        if (!hit) return;
        const keepGroup = hit.group;
        const keepTitle = hit.cluster.title;
        const cid = hit.cluster.id;
        let clusterNodeCount = 0;
        state.tree.forEach((g) => g.clusters.forEach((cw) => {
          if (cw.cluster.id === cid) clusterNodeCount = cw.nodes.length;
        }));
        await apiJSON("/api/node/delete", {
          method: "POST",
          body: JSON.stringify({ node_id: hit.node.id }),
        });
        if (clusterNodeCount <= 1) {
          const recreated = await apiJSON("/api/cluster/create", {
            method: "POST",
            body: JSON.stringify({ domain_group: keepGroup, title: keepTitle }),
          });
          await loadTree(false, recreated.cluster_id);
        } else {
          await loadTree(false, cid);
        }
      };
      card.appendChild(cleanBar);
    }
    return card;
  }

  function renderMatrixCellContent(td, rawStr) {
    const trimmed = String(rawStr || "").trim();
    if (!trimmed) {
      td.textContent = "-";
      return;
    }
    // Check explicit http(s):// URL or bare domain/path URL
    let urlCandidate = "";
    if (isSafeHttpURL(trimmed)) {
      urlCandidate = trimmed;
    } else if (/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+(?::\d+)?\/\S+$/i.test(trimmed)) {
      if (isSafeHttpURL("https://" + trimmed)) {
        urlCandidate = "https://" + trimmed;
      }
    }

    if (urlCandidate) {
      const fmt = formatCompactDisplayURL(urlCandidate);
      const a = document.createElement("a");
      a.className = "clean-link";
      a.href = urlCandidate;
      a.title = fmt.fullTitle;
      a.target = "_blank";
      a.rel = "noopener noreferrer";
      a.textContent = fmt.label;
      td.appendChild(a);
      return;
    }

    // Decode any raw percent-encoded UTF-8 sequences (e.g. C%E5%85%AD...pdf) so unbroken hex strings never blow out column width!
    const decoded = safeDecodePercentRuns(trimmed);
    td.textContent = decoded;
    if (decoded !== trimmed) {
      td.title = decoded;
    }
  }

  function buildComparisonMatrixDOM(blk, sourceById) {
    const card = document.createElement("section");
    card.className = "pure-card";

    const cols = Array.isArray(blk.cols) && blk.cols.length ? blk.cols : ["方案", "官网", "核心费用"];
    const rows = Array.isArray(blk.rows) ? [...blk.rows] : [];

    const titleDiv = document.createElement("div");
    titleDiv.className = "matrix-card-title";
    titleDiv.innerHTML = `<span>⊞</span><span>${esc(blk.title || "方案与费用横向对比")}</span>`;
    card.appendChild(titleDiv);

    if (blk.is_anchor_diff && blk.link_reason) {
      const sub = document.createElement("div");
      sub.className = "matrix-subreason";
      sub.textContent = "↳ " + blk.link_reason;
      card.appendChild(sub);
    }

    const wrap = document.createElement("div");
    wrap.className = "table-scroll";
    const table = document.createElement("table");
    table.className = "matrix-table";

    let sortAsc = true;
    function drawTable() {
      table.innerHTML = "";
      const thead = document.createElement("thead");
      const hr = document.createElement("tr");
      cols.forEach((colName, cIdx) => {
        const th = document.createElement("th");
        th.textContent = colName;
        th.title = "点击按此列排序";
        th.addEventListener("click", () => {
          sortAsc = !sortAsc;
          rows.sort((a, b) => {
            const va = getCellPlainText(a, colName, cIdx);
            const vb = getCellPlainText(b, colName, cIdx);
            return sortAsc ? va.localeCompare(vb, "zh-CN") : vb.localeCompare(va, "zh-CN");
          });
          drawTable();
        });
        hr.appendChild(th);
      });
      thead.appendChild(hr);
      table.appendChild(thead);

      const tbody = document.createElement("tbody");
      rows.forEach((row) => {
        const tr = document.createElement("tr");
        cols.forEach((colName, cIdx) => {
          const td = document.createElement("td");
          const rawCell = row.cells && row.cells[colName];
          const cell = (rawCell && typeof rawCell === "object") ? rawCell : (rawCell != null ? { val: String(rawCell) } : {});
          if (cIdx === 0) {
            td.className = "entity-name-cell";
            if (Array.isArray(cell.diff) && cell.diff.length > 0) {
              td.textContent = cell.diff.map((d) => `${d.m}: ${d.v}`).join(" / ");
            } else {
              const firstVal = (cell.val && String(cell.val).trim()) || row.entity || "";
              renderMatrixCellContent(td, firstVal);
            }
          } else if (colName === "官网" || colName.toLowerCase() === "url") {
            const candidateURL = (row.url && String(row.url).trim()) || (cell.val && String(cell.val).trim()) || "";
            renderMatrixCellContent(td, candidateURL);
          } else {
            if (Array.isArray(cell.diff) && cell.diff.length > 0) {
              const pill = document.createElement("button");
              pill.type = "button";
              pill.className = "conflict-pill";
              const summaryParts = cell.diff.map((d) => `${d.m}: ${d.v}`);
              pill.textContent = "分歧 · " + summaryParts.join("  vs  ");
              pill.addEventListener("click", (ev) => {
                ev.stopPropagation();
                showEvidencePopover(pill, cell.diff, sourceById);
              });
              td.appendChild(pill);
            } else {
              const valStr = cell.val != null ? String(cell.val).trim() : "";
              renderMatrixCellContent(td, valStr);
            }
          }
          tr.appendChild(td);
        });
        tbody.appendChild(tr);
      });
      table.appendChild(tbody);
    }

    drawTable();
    wrap.appendChild(table);
    card.appendChild(wrap);
    return card;
  }

  function showEvidencePopover(anchorEl, diffs, sourceById) {
    const pop = el("evidencePopover");
    let primaryDomain = "官方核验页";
    let primaryURL = "";
    let primaryQuote = "";
    const notes = [];

    diffs.forEach((d) => {
      const src = (d.sid && sourceById[d.sid]) || {};
      if (!primaryURL && (d.url || src.url)) {
        primaryURL = d.url || src.url;
        primaryDomain = src.domain || formatCompactDisplayURL(primaryURL).label;
      }
      if (!primaryQuote && d.quote) {
        primaryQuote = d.quote;
      } else if (d.quote) {
        notes.push(`${d.m}: ${d.quote}`);
      }
    });

    pop.innerHTML = `
      <div class="popover-title">
        <span>🔍 来源依据 · ${primaryURL ? `<a class="clean-link" href="${esc(primaryURL)}" target="_blank" rel="noopener noreferrer">${esc(primaryDomain)}</a>` : esc(primaryDomain)}</span>
        <button type="button" id="btnClosePop" style="border:none;background:none;cursor:pointer;font-size:16px;color:#64748B;">×</button>
      </div>
      ${primaryQuote ? `<div class="popover-quote">“${esc(primaryQuote)}”</div>` : ""}
      <div class="popover-note">${esc(notes.join(" | ") || diffs.map((d) => `${d.m} 检出「${d.v}」`).join("；"))}</div>
    `;
    pop.classList.remove("hidden");

    const rect = anchorEl.getBoundingClientRect();
    const popH = pop.offsetHeight || 160;
    const popW = pop.offsetWidth || 390;
    pop.style.top = Math.max(12, Math.min(window.innerHeight - popH - 16, rect.bottom + 8)) + "px";
    pop.style.left = Math.max(12, Math.min(window.innerWidth - popW - 16, rect.left)) + "px";
    el("btnClosePop").onclick = hidePopover;
  }

  function hidePopover() {
    el("evidencePopover").classList.add("hidden");
  }

  function buildStepPlaybookDOM(blk) {
    const card = document.createElement("section");
    card.className = "pure-card";
    card.innerHTML = `<div class="matrix-card-title"><span>☰</span><span>${esc(blk.title || "主线步骤与常见翻车排障")}</span></div>`;

    if (Array.isArray(blk.steps) && blk.steps.length > 0) {
      const list = document.createElement("div");
      list.className = "steps-list";

      blk.steps.forEach((st) => {
        const isChecked = state.currentCheckedSteps.includes(st.no);
        const item = document.createElement("div");
        item.className = "step-item" + (isChecked ? " checked-step" : "");

        const paramsHTML = (st.params || [])
          .map((p) => `<span class="param-tag">${esc(safeDecodePercentRuns(p))}</span>`)
          .join("");

        item.innerHTML = `
          <div class="step-top">
            <input type="checkbox" class="step-check" ${isChecked ? "checked" : ""} />
            <span class="step-title">${st.no}. ${esc(st.name)}</span>
            <button type="button" class="branch-ask-btn">↳ 在此步追问排障</button>
          </div>
          <div class="step-act">${esc(st.act)}</div>
          ${paramsHTML ? `<div class="step-params">${paramsHTML}</div>` : ""}
        `;

        const chk = item.querySelector(".step-check");
        chk.addEventListener("change", async () => {
          if (chk.checked) {
            if (!state.currentCheckedSteps.includes(st.no)) state.currentCheckedSteps.push(st.no);
          } else {
            state.currentCheckedSteps = state.currentCheckedSteps.filter((n) => n !== st.no);
          }
          item.classList.toggle("checked-step", chk.checked);
          if (state.activeNodeId && !state.activeNodeId.startsWith("INCOGNITO_")) {
            await apiJSON("/api/node/check-steps", {
              method: "POST",
              body: JSON.stringify({ node_id: state.activeNodeId, checked_steps: state.currentCheckedSteps }),
            });
          }
        });

        item.querySelector(".branch-ask-btn").addEventListener("click", () => {
          if (state.activeNodeId) {
            setBranchFocus(state.activeNodeId, `步骤 ${st.no} · ${st.name}`);
          }
        });

        list.appendChild(item);
      });
      card.appendChild(list);
    }

    if (Array.isArray(blk.pitfalls) && blk.pitfalls.length > 0) {
      const pSec = document.createElement("div");
      pSec.className = "pitfalls-section";
      pSec.innerHTML = `<div class="pitfall-heading">↳ 避坑指南与常见问题</div>`;
      blk.pitfalls.forEach((pf) => {
        const lvl = (pf.level || "TIP").toUpperCase();
        const labelMap = {
          FATAL: "必避大坑",
          DESYNC: "常见翻车",
          TIP: "实用贴士",
        };
        const pCard = document.createElement("div");
        pCard.className = `pitfall-card level-${lvl}`;
        pCard.innerHTML = `
          <div><span class="pitfall-badge">${esc(labelMap[lvl] || lvl)}</span><strong>${esc(pf.q)}</strong></div>
          <div style="margin-top:4px;color:#334155;">${esc(pf.a)}</div>
        `;
        pSec.appendChild(pCard);
      });
      card.appendChild(pSec);
    }

    return card;
  }

  function renderGreetingPortal(rawInput, treeData) {
    hidePopover();
    hideTreeMenu();
    const canvas = el("resultCanvas");
    canvas.innerHTML = "";

    const banner = document.createElement("div");
    banner.className = "anchor-banner";
    banner.innerHTML = `
      <div class="banner-left">
        <span>⚓</span>
        <span>AnchorSeek 是纯粹的搜索引擎而非聊天助手（0 Token 拦截寒暄）· 已为您展开近期意图簇与推荐方案归档</span>
      </div>
      ${rawInput ? `<button type="button" class="unlink-btn" id="btnForceSearchGreeting">仍然全网搜索「${esc(rawInput)}」</button>` : ""}
    `;
    canvas.appendChild(banner);
    const forceBtn = banner.querySelector("#btnForceSearchGreeting");
    if (forceBtn) {
      forceBtn.onclick = () => triggerSearch(rawInput, { forceWebGreeting: true });
    }

    const grid = document.createElement("div");
    grid.className = "portal-grid";
    (treeData || state.tree).forEach((grp) => {
      grp.clusters.forEach((cw) => {
        const card = document.createElement("div");
        card.className = "portal-cluster-card";
        const ents = (cw.cluster.entities || []).map((e) => e.name).join(" · ");
        const stepsPreview = (cw.nodes || []).map((n, idx) => `${idx + 1}. ${n.chapter_title}`).join(" → ");
        card.innerHTML = `
          <div style="font-size:12px;color:#4F46E5;font-weight:700;">${esc(grp.domain_group)}</div>
          <div style="font-size:15.5px;font-weight:700;margin:4px 0 6px;">${esc(cw.cluster.title)}</div>
          ${ents ? `<div style="font-size:12.5px;color:#0F172A;margin-bottom:6px;">已锚定实体：<strong>${esc(ents)}</strong></div>` : ""}
          <div style="font-size:12px;color:#64748B;">意图演化链：${esc(stepsPreview)}</div>
        `;
        card.onclick = () => {
          if (cw.nodes && cw.nodes.length) {
            selectNode(cw.cluster.id, cw.nodes[cw.nodes.length - 1]);
          }
        };
        grid.appendChild(card);
      });
    });
    canvas.appendChild(grid);
    el("footerSources").textContent = "来源参考：本地 SQLite 0-Token 意图簇归档桌面";
  }

  function renderFooterSources(sources) {
    const box = el("footerSources");
    if (!sources || !sources.length) {
      box.textContent = "来源参考：本地归档快照";
      return;
    }
    const links = sources.slice(0, 4).map((s, idx) => {
      const label = s.domain || extractShortHost(s.url) || s.title;
      return `<a href="${esc(s.url)}" title="${esc(safeDecodePercentRuns(s.url))}" target="_blank" rel="noopener noreferrer">${idx + 1}. ${esc(label)}</a>`;
    });
    box.innerHTML = `<span>来源参考:</span>` + links.join("");
  }

  function isCoreVisualBlockObj(b) {
    return !!b && (b.block === "quick_verdict" || b.block === "comparison_matrix" || b.block === "step_playbook");
  }

  function restoreCanvasOnFailedSearch(prevBlocks, errMsg) {
    if (Array.isArray(prevBlocks) && prevBlocks.length > 0) {
      state.currentBlocks = prevBlocks;
      renderBlocksToCanvas(prevBlocks);
    } else {
      state.currentBlocks = [];
      const canvas = el("resultCanvas");
      canvas.innerHTML = `<section class="pure-card" style="border-color:#FECACA;background:#FEF2F2;"><div class="card-kicker"><span style="color:#DC2626;">⚠ 本次检索未生成结构化卡片</span></div><div class="verdict-summary" style="color:#991B1B;font-size:13.5px;">${esc(errMsg)}</div></section>`;
    }
  }

  async function triggerSearch(queryText, extra = {}) {
    const q = String(queryText || "").trim();
    hidePopover();
    hideTreeMenu();
    if (state.activeSearchAbort) {
      state.activeSearchAbort.abort();
    }
    const abortCtrl = new AbortController();
    state.activeSearchAbort = abortCtrl;

    const prevBlocks = Array.isArray(state.currentBlocks) ? [...state.currentBlocks] : [];
    setStatusStrip("正在启动零广告检索管线...", { isError: false, hidden: false, cancellable: true });

    const selectedIDs = state.providers.filter((p) => p.enabled).map((p) => p.provider_id);
    const hasBranchFocus = !extra.detachAnchor && !!state.focusedBranchNodeId;
    const payload = {
      query: q,
      mode: state.mode,
      provider_ids: selectedIDs,
      active_cluster_id: hasBranchFocus ? state.activeClusterId : "",
      focused_node_id: hasBranchFocus ? state.focusedBranchNodeId : "",
      detach_anchor: !!extra.detachAnchor,
      force_web_greeting: !!extra.forceWebGreeting,
      incognito: state.incognito,
    };

    const streamedBlocks = [];
    try {
      const resp = await fetch("/api/search", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
        signal: abortCtrl.signal,
      });
      if (!resp.ok) {
        const errObj = await resp.json().catch(() => ({}));
        throw new Error(errObj.error || ("HTTP " + resp.status));
      }

      const reader = resp.body.getReader();
      const decoder = new TextDecoder("utf-8");
      let buffer = "";

      while (true) {
        const { value, done } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        let nlIdx;
        while ((nlIdx = buffer.indexOf("\n")) >= 0) {
          const line = buffer.slice(0, nlIdx).trim();
          buffer = buffer.slice(nlIdx + 1);
          if (!line.startsWith("data:")) continue;
          const evt = JSON.parse(line.slice(5).trim());
          handleSearchEvent(evt, q, streamedBlocks, prevBlocks);
        }
      }
    } catch (err) {
      if (abortCtrl.signal.aborted) {
        if (state.activeSearchAbort === abortCtrl) {
          state.activeSearchAbort = null;
          setStatusStrip("已手动取消本次检索", { isError: false, hidden: false });
          setTimeout(() => {
            if (!state.activeSearchAbort) setStatusStrip("", { hidden: true });
          }, 2200);
          if (!streamedBlocks.some(isCoreVisualBlockObj) && prevBlocks.length > 0) {
            state.currentBlocks = prevBlocks;
            renderBlocksToCanvas(prevBlocks);
          }
        }
        return;
      }
      if (state.activeSearchAbort === abortCtrl) state.activeSearchAbort = null;
      setStatusStrip("检索中止：" + err.message, { isError: true, hidden: false });
      if (!streamedBlocks.some(isCoreVisualBlockObj)) {
        restoreCanvasOnFailedSearch(prevBlocks, err.message);
      }
    } finally {
      if (state.activeSearchAbort === abortCtrl) state.activeSearchAbort = null;
    }
  }

  function handleSearchEvent(evt, rawQ, streamedBlocks, prevBlocks) {
    if (evt.event === "portal_intercept") {
      setStatusStrip("", { hidden: true });
      if (evt.tree) {
        state.tree = normalizeTreeData(evt.tree);
        renderSidebarTree();
      }
      renderGreetingPortal(rawQ, evt.tree);
    } else if (evt.event === "cluster_created") {
      if (evt.tree) {
        state.tree = normalizeTreeData(evt.tree);
      }
      const created = evt.cluster;
      if (created && created.id) {
        let matchedCW = null;
        let matchedGroup = created.domain_group;
        (state.tree || []).forEach((g) => {
          (g.clusters || []).forEach((cw) => {
            if (cw.cluster.id === created.id) {
              matchedCW = cw;
              matchedGroup = g.domain_group;
            }
          });
        });
        if (matchedCW && matchedCW.nodes && matchedCW.nodes.length > 0) {
          selectNode(created.id, matchedCW.nodes[matchedCW.nodes.length - 1]);
        } else {
          selectEmptyCluster(created, matchedGroup);
        }
      } else {
        renderSidebarTree();
      }
      setStatusStrip("✓ " + (evt.message || "已在本地新建意图分类（0 Token）"), { isError: false, hidden: false });
      setTimeout(() => {
        if (!state.activeSearchAbort) setStatusStrip("", { hidden: true });
      }, 4200);
    } else if (evt.event === "status") {
      setStatusStrip(evt.message, { isError: false, hidden: false, cancellable: true });
    } else if (evt.event === "block" && evt.block) {
      streamedBlocks.push(evt.block);
      state.currentBlocks = streamedBlocks;
      renderBlocksToCanvas(streamedBlocks);
    } else if (evt.event === "done") {
      setStatusStrip("", { hidden: true });
      state.focusedBranchNodeId = "";
      state.focusedBranchLabel = "";
      updateFocusPill();
      if (evt.tree) {
        state.tree = normalizeTreeData(evt.tree);
      }
      if (evt.node) {
        state.activeClusterId = evt.node.cluster_id || state.activeClusterId;
        state.activeNodeId = evt.node.id;
        state.currentBlocks = evt.node.blocks || streamedBlocks;
        state.currentCheckedSteps = evt.node.checked_steps || [];
        renderBlocksToCanvas(state.currentBlocks);
      }
      renderSidebarTree();
    } else if (evt.event === "error") {
      setStatusStrip("错误：" + evt.message, { isError: true, hidden: false });
      if (!streamedBlocks.some(isCoreVisualBlockObj)) {
        restoreCanvasOnFailedSearch(prevBlocks, evt.message);
      }
    }
  }

  async function writeTextToClipboard(text) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      try {
        await navigator.clipboard.writeText(text);
        return;
      } catch (_) {}
    }
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.setAttribute("readonly", "readonly");
    ta.style.cssText = "position:fixed;top:-9999px;left:-9999px;opacity:0;";
    document.body.appendChild(ta);
    ta.select();
    document.execCommand("copy");
    ta.remove();
  }

  function mdEscapeCellJS(str) {
    const s = String(str == null ? "" : str).replace(/[\r\n]+/g, " ").replace(/\|/g, "\\|").trim();
    return s || "-";
  }

  function formatBlocksToMarkdownFallback(title, rawQuery, blocks, checkedSteps) {
    const lines = [`# ${title || rawQuery || "检索结果"}`, ""];
    if (rawQuery && rawQuery !== title) {
      lines.push(`> 原始检索：${rawQuery}`, "");
    }
    const checkedSet = new Set(Array.isArray(checkedSteps) ? checkedSteps : []);
    let sources = [];
    (blocks || []).forEach((blk) => {
      if (!blk) return;
      if (blk.block === "quick_verdict") {
        lines.push(`## 📌 ${blk.title || "核心定论"}`, "");
        if (blk.summary) lines.push(String(blk.summary).trim(), "");
        if (Array.isArray(blk.facts) && blk.facts.length > 0) {
          blk.facts.forEach((f) => {
            if (f.k && f.v) lines.push(`- **${f.k}**：${safeDecodePercentRuns(f.v)}`);
            else if (f.k || f.v) lines.push(`- ${f.k || safeDecodePercentRuns(f.v)}`);
          });
          lines.push("");
        }
      } else if (blk.block === "comparison_matrix" && Array.isArray(blk.rows) && blk.rows.length > 0) {
        const cols = Array.isArray(blk.cols) && blk.cols.length > 0 ? blk.cols : ["方案"];
        lines.push(`## ⊞ ${blk.title || "方案横向对比"}`, "");
        lines.push("| " + cols.map(mdEscapeCellJS).join(" | ") + " |");
        lines.push("| " + cols.map(() => ":---").join(" | ") + " |");
        blk.rows.forEach((r) => {
          const cells = cols.map((cName, ci) => mdEscapeCellJS(getCellPlainText(r, cName, ci)));
          lines.push("| " + cells.join(" | ") + " |");
        });
        lines.push("");
      } else if (blk.block === "step_playbook") {
        const steps = Array.isArray(blk.steps) ? blk.steps : [];
        const pfs = Array.isArray(blk.pitfalls) ? blk.pitfalls : [];
        if (!steps.length && !pfs.length) return;
        lines.push(`## ☰ ${blk.title || (steps.length ? "执行步骤" : "避坑指南与常见问题")}`, "");
        steps.forEach((st, idx) => {
          const no = st.no || (idx + 1);
          const chk = checkedSet.has(no) ? "x" : " ";
          const params = Array.isArray(st.params) && st.params.length ? ` （${st.params.map((p) => "`" + p + "`").join(" · ")}）` : "";
          lines.push(`- [${chk}] **${no}. ${st.name || ""}**${st.act ? "：" + st.act : ""}${params}`);
        });
        if (steps.length) lines.push("");
        if (pfs.length) {
          if (steps.length) lines.push("### 避坑指南与常见问题", "");
          const badgeMap = { FATAL: "必避大坑", DESYNC: "常见翻车", TIP: "实用贴士" };
          pfs.forEach((pf) => {
            const b = badgeMap[String(pf.level || "").toUpperCase()] || "实用贴士";
            lines.push(`- **[${b}] ${pf.q || ""}**${pf.a ? "：" + pf.a : ""}`);
          });
          lines.push("");
        }
      } else if (blk.block === "sources" && Array.isArray(blk.items)) {
        sources = sources.concat(blk.items);
      }
    });
    if (sources.length > 0) {
      lines.push("## 来源参考", "");
      sources.forEach((s, i) => {
        const lbl = s.title || s.domain || extractShortHost(s.url) || ("信源 " + (i + 1));
        lines.push(s.url ? `${i + 1}. [${lbl}](${s.url})` : `${i + 1}. ${lbl}`);
      });
      lines.push("");
    }
    return lines.join("\n").trim() + "\n";
  }

  function flashCopyMDButton() {
    const lbl = el("lblCopyMarkdown");
    if (!lbl) return;
    lbl.textContent = "✓ 已复制";
    setTimeout(() => { lbl.textContent = "复制 MD"; }, 2000);
  }

  async function copyNodeMarkdownByID(nodeObj, domainGroup, clusterTitle) {
    try {
      let md = "";
      if (nodeObj && nodeObj.id && !String(nodeObj.id).startsWith("INCOGNITO_")) {
        const data = await apiJSON(`/api/export/markdown?node_id=${encodeURIComponent(nodeObj.id)}&format=json`);
        md = data.markdown || "";
      } else if (nodeObj) {
        md = formatBlocksToMarkdownFallback(nodeObj.chapter_title, nodeObj.raw_query, nodeObj.blocks, nodeObj.checked_steps);
      }
      if (!md) throw new Error("当前条目尚无可复制内容");
      await writeTextToClipboard(md);
      flashCopyMDButton();
      setStatusStrip(`✓ 已复制「${(nodeObj && nodeObj.chapter_title) || "当前条目"}」为 Markdown（可直接粘贴到 Obsidian / Notion / GitHub / 微信）`, { isError: false, hidden: false });
      setTimeout(() => { if (!state.activeSearchAbort) setStatusStrip("", { hidden: true }); }, 3000);
    } catch (err) {
      setStatusStrip("复制 Markdown 失败：" + err.message, { isError: true, hidden: false });
    }
  }

  async function copyClusterMarkdownByID(clusterId, labelText) {
    try {
      const data = await apiJSON(`/api/export/markdown?cluster_id=${encodeURIComponent(clusterId)}&format=json`);
      await writeTextToClipboard(data.markdown || "");
      flashCopyMDButton();
      setStatusStrip(`✓ 已复制整簇「${labelText || "当前意图簇"}」全部章节 Markdown`, { isError: false, hidden: false });
      setTimeout(() => { if (!state.activeSearchAbort) setStatusStrip("", { hidden: true }); }, 3200);
    } catch (err) {
      setStatusStrip("复制整簇 Markdown 失败：" + err.message, { isError: true, hidden: false });
    }
  }

  async function exportMarkdownByParams({ nodeId = "", clusterId = "" }) {
    const qs = nodeId
      ? `node_id=${encodeURIComponent(nodeId)}`
      : `cluster_id=${encodeURIComponent(clusterId)}`;
    try {
      const res = await fetch(`/api/export/markdown?${qs}`);
      if (!res.ok) {
        const err = await res.json().catch(() => ({}));
        throw new Error(err.error || "Markdown 导出失败");
      }
      const blob = await res.blob();
      const disp = res.headers.get("Content-Disposition") || "";
      let fname = "AnchorSeek-Export.md";
      const m = disp.match(/filename\*=UTF-8''([^;]+)/i) || disp.match(/filename="?([^";]+)"?/i);
      if (m && m[1]) fname = decodeURIComponent(m[1]);
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = fname;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      setStatusStrip(`✓ 已导出 Markdown 文件：${fname}`, { isError: false, hidden: false });
      setTimeout(() => { if (!state.activeSearchAbort) setStatusStrip("", { hidden: true }); }, 3200);
    } catch (err) {
      setStatusStrip("导出 Markdown 失败：" + err.message, { isError: true, hidden: false });
    }
  }

  async function copyCurrentViewMarkdown(ev) {
    if (ev && ev.shiftKey && state.activeClusterId) {
      await exportMarkdownByParams({ clusterId: state.activeClusterId });
      return;
    }
    if (state.activeNodeId && !String(state.activeNodeId).startsWith("INCOGNITO_")) {
      const hit = findNodeInTree(state.activeNodeId);
      await copyNodeMarkdownByID(hit ? hit.node : { id: state.activeNodeId }, hit ? hit.group : "", hit ? hit.cluster.title : "");
      return;
    }
    if (state.currentBlocks && state.currentBlocks.length > 0) {
      const q = el("searchInput").value.trim();
      const md = formatBlocksToMarkdownFallback(q, q, state.currentBlocks, state.currentCheckedSteps);
      await writeTextToClipboard(md);
      flashCopyMDButton();
      setStatusStrip("✓ 已复制当前检索卡片为 Markdown", { isError: false, hidden: false });
      setTimeout(() => { if (!state.activeSearchAbort) setStatusStrip("", { hidden: true }); }, 2800);
      return;
    }
    if (state.activeClusterId) {
      await copyClusterMarkdownByID(state.activeClusterId, "当前意图簇");
      return;
    }
    alert("请先打开一个条目或意图簇再复制 Markdown。");
  }

  async function exportDualSoulPDF() {
    if (!state.activeClusterId) {
      alert("请先在左侧选择一个意图簇再导出双魂 PDF。");
      return;
    }
    setStatusStrip("正在生成印刷级矢量章节 PDF 并封入无损 AnchorPack JSON 数据流...", { isError: false, hidden: false });
    try {
      const res = await fetch(`/api/export/dualsoul-pdf?cluster_id=${encodeURIComponent(state.activeClusterId)}`);
      if (!res.ok) {
        const err = await res.json().catch(() => ({}));
        throw new Error(err.error || "PDF 生成失败");
      }
      const blob = await res.blob();
      const disp = res.headers.get("Content-Disposition") || "";
      let fname = "AnchorSeek-Playbook.pdf";
      const m = disp.match(/filename\*=UTF-8''([^;]+)/i) || disp.match(/filename="?([^";]+)"?/i);
      if (m && m[1]) fname = decodeURIComponent(m[1]);

      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = fname;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      setStatusStrip("✓ 双魂 PDF 已导出（微信/阅读器可直接阅读，拖回 AnchorSeek 2毫秒无损还原意图树）", { isError: false, hidden: false });
      setTimeout(() => setStatusStrip("", { hidden: true }), 4000);
    } catch (e) {
      setStatusStrip("导出失败：" + e.message, { isError: true, hidden: false });
    }
  }

  function openSettingsModal(defaultTab) {
    renderProvidersSettingsTable();
    loadProfileInspector();
    loadTrustedHubs();
    el("modalSettings").classList.remove("hidden");
    if (defaultTab) switchSettingsTab(defaultTab);
  }

  function switchSettingsTab(tabId) {
    document.querySelectorAll(".tab-btn").forEach((b) => {
      b.classList.toggle("active", b.dataset.tab === tabId);
    });
    document.querySelectorAll(".tab-pane").forEach((p) => {
      p.classList.toggle("hidden", p.id !== tabId);
    });
    if (tabId === "tabExploreHubs") {
      loadTrustedHubs();
    }
  }

  function setHubStatusMsg(msg, isError = false) {
    const box = el("hubStatusMsg");
    if (!box) return;
    if (!msg) {
      box.classList.add("hidden");
      box.classList.remove("is-error");
      box.textContent = "";
      return;
    }
    box.textContent = msg;
    box.classList.remove("hidden");
    box.classList.toggle("is-error", !!isError);
  }

  function formatShortDate(ms) {
    if (!ms || ms <= 0) return "";
    try {
      const d = new Date(ms);
      if (isNaN(d.getTime())) return "";
      const yyyy = d.getFullYear();
      const mm = String(d.getMonth() + 1).padStart(2, "0");
      const dd = String(d.getDate()).padStart(2, "0");
      return `${yyyy}-${mm}-${dd}`;
    } catch (_) {
      return "";
    }
  }

  async function loadTrustedHubs() {
    try {
      const data = await apiJSON("/api/hubs");
      state.trustedHubs = data.hubs || [];
      state.importedPackStates = data.pack_states || {};
      if (state.selectedHubFilterId !== "ALL" && !state.trustedHubs.some((h) => h.hub_id === state.selectedHubFilterId)) {
        state.selectedHubFilterId = "ALL";
      }
      renderExploreHubsTab();
    } catch (err) {
      setHubStatusMsg("读取订阅源状态失败：" + err.message, true);
    }
  }

  function renderExploreHubsTab() {
    const bar = el("hubSourcesBar");
    const grid = el("hubPacksGrid");
    if (!bar || !grid) return;

    bar.innerHTML = "";
    const hubs = state.trustedHubs || [];

    if (hubs.length > 0) {
      const totalPacks = hubs.reduce((acc, h) => acc + (((h.cached_index && h.cached_index.packs) || []).length), 0);
      const allPill = document.createElement("div");
      allPill.className = "hub-source-pill" + (state.selectedHubFilterId === "ALL" ? " active" : "");
      allPill.textContent = `全部源 (${totalPacks})`;
      allPill.onclick = () => {
        state.selectedHubFilterId = "ALL";
        renderExploreHubsTab();
      };
      bar.appendChild(allPill);

      hubs.forEach((h) => {
        const pCount = ((h.cached_index && h.cached_index.packs) || []).length;
        const pill = document.createElement("div");
        pill.className = "hub-source-pill" + (state.selectedHubFilterId === h.hub_id ? " active" : "");
        pill.title = h.description ? `${h.description} (${h.index_url})` : h.index_url;

        const lbl = document.createElement("span");
        lbl.textContent = `${h.hub_title} (${pCount})`;
        lbl.onclick = () => {
          state.selectedHubFilterId = h.hub_id;
          renderExploreHubsTab();
        };
        pill.appendChild(lbl);

        const refBtn = document.createElement("button");
        refBtn.type = "button";
        refBtn.className = "hub-pill-icon-btn";
        refBtn.textContent = "↻";
        refBtn.title = "刷新此订阅源";
        refBtn.onclick = async (ev) => {
          ev.stopPropagation();
          await refreshHubByID(h.hub_id, h.hub_title);
        };
        pill.appendChild(refBtn);

        const delBtn = document.createElement("button");
        delBtn.type = "button";
        delBtn.className = "hub-pill-icon-btn";
        delBtn.textContent = "×";
        delBtn.title = "退订此订阅源（不影响已拉取到本地的意图簇）";
        delBtn.onclick = async (ev) => {
          ev.stopPropagation();
          if (!confirm(`确定退订「${h.hub_title}」吗？（已拉取到本地 SQLite 的意图簇将完整保留）`)) return;
          try {
            const res = await apiJSON("/api/hubs/delete", {
              method: "POST",
              body: JSON.stringify({ hub_id: h.hub_id }),
            });
            state.trustedHubs = res.hubs || [];
            state.importedPackStates = res.pack_states || {};
            if (state.selectedHubFilterId === h.hub_id) state.selectedHubFilterId = "ALL";
            setHubStatusMsg(`已退订「${h.hub_title}」`);
            renderExploreHubsTab();
          } catch (err) {
            setHubStatusMsg("退订失败：" + err.message, true);
          }
        };
        pill.appendChild(delBtn);

        bar.appendChild(pill);
      });
    }

    grid.innerHTML = "";
    if (hubs.length === 0) {
      grid.innerHTML = `
        <div class="hub-empty-box">
          <strong>尚未添加任何静态意图库订阅源（零预置广告源 · 100% 由您自主决定信任谁）</strong>
          <div style="margin-top:6px;">
            1. 粘贴任意遵循 <code>AnchorHub/1.0</code> 协议的 GitHub Raw / GitHub Pages <code>index.json</code> 地址即可订阅，按需一键拉取单个课题到本地 SQLite。<br/>
            2. 拉取后的意图簇可在任意步骤下自由打勾或追问排障；当原作者更新远端攻略时，点击<strong>「增量同步」</strong>即可自动合并新章节，<strong>100% 保留您本地的排障子分支与打勾进度</strong>。<br/>
            3. 想发布自己的意图库？直接使用发行包与仓库内置的 <code>hub-template/</code> 目录，把导出的 <code>.anchor.json</code> 丢进 <code>packs/</code> 并运行 <code>python3 scripts/build_index.py</code>（或推送到 GitHub 自动触发 Actions）即可零服务器开库。
          </div>
        </div>
      `;
      return;
    }

    const filterKws = String(state.hubPackFilterQuery || "")
      .trim()
      .toLowerCase()
      .split(/\s+/)
      .filter(Boolean);

    const flatEntries = [];
    hubs.forEach((h) => {
      if (state.selectedHubFilterId !== "ALL" && h.hub_id !== state.selectedHubFilterId) return;
      const packs = (h.cached_index && h.cached_index.packs) || [];
      packs.forEach((pk) => {
        const searchBlob = [
          h.hub_title,
          h.maintainer,
          pk.domain_group,
          pk.cluster_title,
          pk.summary,
          ...(pk.tags || []),
          ...(pk.verified_models || []),
        ].join(" ").toLowerCase();
        if (filterKws.length > 0 && !filterKws.every((kw) => searchBlob.includes(kw))) {
          return;
        }
        flatEntries.push({ hub: h, pack: pk });
      });
    });

    if (flatEntries.length === 0) {
      grid.innerHTML = `<div class="hub-empty-box">当前筛选条件下未找到匹配的远端意图簇。</div>`;
      return;
    }

    flatEntries.forEach(({ hub, pack }) => {
      const localSt = state.importedPackStates[pack.pack_id] || null;
      const hasUpdate = !!(localSt && pack.updated_at_ms && pack.updated_at_ms > (localSt.imported_updated_at_ms || 0));

      const card = document.createElement("div");
      card.className = "hub-pack-card";

      const topDiv = document.createElement("div");
      const metaRow = document.createElement("div");
      metaRow.className = "hub-pack-meta";
      const dateStr = formatShortDate(pack.updated_at_ms || hub.cached_index.updated_at_ms);
      metaRow.innerHTML = `<span class="hub-domain-badge">${esc(pack.domain_group || "社区精选")}</span><span>${pack.node_count || 1} 章节${dateStr ? " · " + esc(dateStr) : ""}</span>`;
      topDiv.appendChild(metaRow);

      const titleDiv = document.createElement("div");
      titleDiv.className = "hub-pack-title";
      titleDiv.textContent = pack.cluster_title;
      topDiv.appendChild(titleDiv);

      if (pack.summary) {
        const sumDiv = document.createElement("div");
        sumDiv.className = "hub-pack-summary";
        sumDiv.style.marginTop = "6px";
        sumDiv.textContent = pack.summary;
        topDiv.appendChild(sumDiv);
      }

      const tagItems = [
        ...((pack.verified_models || []).map((m) => "核验:" + m)),
        ...(pack.tags || []),
      ].slice(0, 5);
      if (tagItems.length > 0) {
        const tagsDiv = document.createElement("div");
        tagsDiv.className = "hub-pack-tags";
        tagsDiv.style.marginTop = "8px";
        tagsDiv.innerHTML = tagItems.map((t) => `<span class="param-tag">${esc(t)}</span>`).join("");
        topDiv.appendChild(tagsDiv);
      }
      card.appendChild(topDiv);

      const foot = document.createElement("div");
      foot.className = "hub-pack-foot";

      const srcCap = document.createElement("div");
      srcCap.className = "hub-source-caption";
      srcCap.title = hub.hub_title + (hub.maintainer ? " · @" + hub.maintainer : "");
      srcCap.textContent = `源：${hub.hub_title}${pack.sha256 ? " · SHA256✓" : ""}`;
      foot.appendChild(srcCap);

      const btnGroup = document.createElement("div");
      btnGroup.style.cssText = "display:flex;align-items:center;gap:6px;flex-shrink:0;";

      const doPullOrSync = async (btnEl) => {
        const origText = btnEl.textContent;
        btnEl.disabled = true;
        btnEl.textContent = "同步中…";
        try {
          const res = await apiJSON("/api/hubs/pull-pack", {
            method: "POST",
            body: JSON.stringify({
              hub_id: hub.hub_id,
              index_url: hub.index_url,
              pack_url: pack.pack_url,
              sha256: pack.sha256 || "",
              updated_at_ms: pack.updated_at_ms || 0,
            }),
          });
          state.importedPackStates = res.pack_states || state.importedPackStates;
          const sr = res.sync || {};
          if (sr.is_incremental) {
            setHubStatusMsg(`✓ 已无损增量同步「${pack.cluster_title}」：更新 ${sr.updated_nodes || 0} 章、新增 ${sr.added_nodes || 0} 章，完整保留本地追问 ${sr.preserved_local || 0} 条与已打勾步骤 ${sr.preserved_checkmarks || 0} 处`);
          } else {
            setHubStatusMsg(`✓ 已拉取归档「${pack.domain_group} · ${pack.cluster_title}」（共 ${sr.added_nodes || pack.node_count || 1} 章，标记为 imported 不污染个人画像）`);
          }
          await loadTree(false, res.cluster_id);
          renderExploreHubsTab();
        } catch (err) {
          setHubStatusMsg(`拉取「${pack.cluster_title}」失败：` + err.message, true);
          btnEl.disabled = false;
          btnEl.textContent = origText;
        }
      };

      if (!localSt) {
        const pullBtn = document.createElement("button");
        pullBtn.type = "button";
        pullBtn.className = "primary-btn hub-btn-pull";
        pullBtn.textContent = "⬇ 一键拉取";
        pullBtn.onclick = () => doPullOrSync(pullBtn);
        btnGroup.appendChild(pullBtn);
      } else if (hasUpdate) {
        const syncBtn = document.createElement("button");
        syncBtn.type = "button";
        syncBtn.className = "hub-btn-update";
        syncBtn.textContent = localSt.local_branch_count > 0
          ? `↻ 增量同步 (保留${localSt.local_branch_count}条追问)`
          : "↻ 增量同步 (有更新)";
        syncBtn.onclick = () => doPullOrSync(syncBtn);
        btnGroup.appendChild(syncBtn);

        const jumpBtn = document.createElement("button");
        jumpBtn.type = "button";
        jumpBtn.className = "mini-tool-btn";
        jumpBtn.style.height = "30px";
        jumpBtn.textContent = "直达";
        jumpBtn.onclick = async () => {
          el("modalSettings").classList.add("hidden");
          await loadTree(false, localSt.cluster_id);
        };
        btnGroup.appendChild(jumpBtn);
      } else {
        const openBtn = document.createElement("button");
        openBtn.type = "button";
        openBtn.className = "action-btn hub-btn-pull";
        openBtn.textContent = "✓ 已归档 · 直达";
        openBtn.onclick = async () => {
          el("modalSettings").classList.add("hidden");
          await loadTree(false, localSt.cluster_id);
        };
        btnGroup.appendChild(openBtn);

        const resyncBtn = document.createElement("button");
        resyncBtn.type = "button";
        resyncBtn.className = "mini-tool-btn";
        resyncBtn.style.height = "30px";
        resyncBtn.title = "重新校验并增量同步（保留本地追问与打勾进度）";
        resyncBtn.textContent = "↻";
        resyncBtn.onclick = () => doPullOrSync(resyncBtn);
        btnGroup.appendChild(resyncBtn);
      }

      foot.appendChild(btnGroup);
      card.appendChild(foot);
      grid.appendChild(card);
    });
  }

  async function refreshHubByID(hubId, label) {
    setHubStatusMsg(`正在刷新${label ? "「" + label + "」" : "全部订阅源"}...`);
    try {
      const res = await apiJSON("/api/hubs/refresh", {
        method: "POST",
        body: JSON.stringify({ hub_id: hubId || "" }),
      });
      state.trustedHubs = res.hubs || [];
      state.importedPackStates = res.pack_states || {};
      if (res.warnings && res.warnings.length > 0) {
        setHubStatusMsg(`已刷新 ${res.refreshed} 个源（部分提醒：${res.warnings.join("；")}）`, true);
      } else {
        setHubStatusMsg(`✓ 已同步最新订阅目录（共刷新 ${res.refreshed} 个源）`);
      }
      renderExploreHubsTab();
    } catch (err) {
      setHubStatusMsg("刷新订阅源失败：" + err.message, true);
    }
  }

  function renderProvidersSettingsTable() {
    const wrap = el("providersConfigList");
    const rowsHTML = state.providers.map((p, idx) => `
      <tr>
        <td style="min-width:42px;"><input type="checkbox" data-idx="${idx}" data-field="enabled" ${p.enabled ? "checked" : ""} /></td>
        <td style="min-width:136px;"><strong>${esc(p.display_name)}</strong>${p.has_native_web ? ' <span class="imported-tag">官方联网</span>' : ""}${p.is_free_zero ? ' <span class="imported-tag" style="color:#059669;">¥0免费</span>' : ""}</td>
        <td style="min-width:142px;"><input type="text" class="text-field" style="height:30px;width:142px;" data-idx="${idx}" data-field="model_id" value="${esc(p.model_id)}" /></td>
        <td style="min-width:215px;"><input type="text" class="text-field" style="height:30px;width:218px;font-size:11.5px;" data-idx="${idx}" data-field="official_url" value="${esc(p.official_url || "")}" title="官方或兼容接口地址" /></td>
        <td style="min-width:176px;"><input type="password" class="text-field" style="height:30px;width:176px;" data-idx="${idx}" data-field="api_key" value="${esc(p.api_key || "")}" placeholder="${p.provider_id === "ollama" ? "本地免 Key" : "粘贴官方 API Key"}" /></td>
        <td style="min-width:78px;"><input type="number" min="30" max="600" step="10" class="text-field" style="height:30px;width:72px;text-align:center;" data-idx="${idx}" data-field="timeout_sec" value="${Number(p.timeout_sec) >= 30 ? Number(p.timeout_sec) : 180}" title="单轮深搜超时秒数（30~600秒，旗舰模型建议180~300秒）" /></td>
        <td style="min-width:64px;text-align:center;"><input type="radio" name="adjudicatorRadio" data-idx="${idx}" ${p.is_adjudicator ? "checked" : ""} /></td>
      </tr>
    `).join("");

    wrap.innerHTML = `
      <table class="matrix-table">
        <thead><tr><th>启用</th><th>官方渠道</th><th>模型代号 (可改)</th><th>接口地址 (可改)</th><th>API Key (硬件/DPAPI加密)</th><th>超时(秒)</th><th>裁判主脑</th></tr></thead>
        <tbody>${rowsHTML}</tbody>
      </table>
    `;
  }

  async function loadProfileInspector() {
    const box = el("profileInspectorBox");
    const data = await apiJSON("/api/profile");
    const prof = data.profile || {};
    const snaps = data.snapshots || [];

    const slotsHTML = (prof.core_slots || []).map((s) =>
      `<div class="fact-chip"><strong>${esc(s.domain)}</strong> (${s.confidence}% · 命中${s.hit_count}次): ${esc(s.depth_hint)}</div>`
    ).join("") || '<span style="color:#64748B;">尚未积累跨会话领域画像槽</span>';

    const seedsHTML = (prof.pending_seeds || []).map((w) => `<span class="param-tag">${esc(w)}</span>`).join(" ") || '<span style="color:#64748B;">空</span>';

    const snapsHTML = snaps.map((sn) =>
      `<button type="button" class="mini-tool-btn" data-ver="${sn.version}">回滚至版本 v${sn.version}</button>`
    ).join(" ");

    box.innerHTML = `
      <div class="sub-box" style="margin-bottom:12px;">
        <h4>稳定领域深度层（版本 v${prof.version || 1}）</h4>
        <div class="facts-chips">${slotsHTML}</div>
      </div>
      <div class="sub-box" style="margin-bottom:12px;">
        <h4>待定孤立种子缓冲池（20 词滑动窗口）</h4>
        <div style="margin-top:6px;">${seedsHTML}</div>
      </div>
      <div class="sub-box">
        <h4>历史快照一键回滚</h4>
        <div style="margin-top:6px;display:flex;gap:6px;flex-wrap:wrap;">${snapsHTML || '<span style="color:#64748B;font-size:12px;">暂无历史变更快照</span>'}</div>
      </div>
    `;
    box.querySelectorAll("[data-ver]").forEach((btn) => {
      btn.onclick = async () => {
        await apiJSON("/api/profile/rollback", {
          method: "POST",
          body: JSON.stringify({ version: Number(btn.dataset.ver) }),
        });
        await loadProfileInspector();
      };
    });
  }

  function applyLocalSearchQuery(rawStr) {
    state.localSearchRaw = String(rawStr || "");
    state.localFilterKeywords = state.localSearchRaw
      .trim()
      .toLowerCase()
      .split(/\s+/)
      .filter(Boolean);
    renderSidebarTree();
    if (state.currentBlocks && state.currentBlocks.length > 0) {
      renderBlocksToCanvas(state.currentBlocks);
    }
  }

  function bindEvents() {
    document.addEventListener("click", (ev) => {
      const pop = el("evidencePopover");
      if (!pop.classList.contains("hidden") && !pop.contains(ev.target) && !ev.target.classList.contains("conflict-pill")) {
        hidePopover();
      }
      const menu = el("treeActionMenu");
      if (menu && !menu.classList.contains("hidden") && !menu.contains(ev.target) && !ev.target.classList.contains("tree-more-btn")) {
        hideTreeMenu();
      }
    });

    // Global Ctrl+K / Cmd+K shortcut for 0-Token local library search
    document.addEventListener("keydown", (ev) => {
      if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === "k") {
        ev.preventDefault();
        const inp = el("localLibrarySearchInput");
        if (inp) {
          inp.focus();
          inp.select();
        }
      } else if (ev.key === "Escape") {
        hideTreeMenu();
        hidePopover();
      }
    });

    const localInp = el("localLibrarySearchInput");
    if (localInp) {
      localInp.addEventListener("input", () => applyLocalSearchQuery(localInp.value));
      localInp.addEventListener("keydown", (ev) => {
        if (ev.key === "Escape") {
          ev.stopPropagation();
          localInp.value = "";
          applyLocalSearchQuery("");
          localInp.blur();
        }
      });
    }

    const clearLocalBtn = el("btnClearLocalSearch");
    if (clearLocalBtn) {
      clearLocalBtn.addEventListener("click", () => {
        if (localInp) localInp.value = "";
        applyLocalSearchQuery("");
      });
    }

    // Organize modal submission
    const orgForm = el("orgForm");
    if (orgForm) {
      orgForm.addEventListener("submit", async (ev) => {
        ev.preventDefault();
        const ctx = state.orgContext;
        if (!ctx) return;
        const targetId = el("orgTargetClusterSelect").value;
        const grpVal = el("orgNewGroupInput").value.trim();
        const titleVal = el("orgNewTitleInput").value.trim();

        try {
          if (ctx.mode === "merge-cluster") {
            const res = await apiJSON("/api/cluster/merge", {
              method: "POST",
              body: JSON.stringify({
                source_cluster_id: ctx.sourceClusterId,
                target_cluster_id: targetId,
                new_domain_group: grpVal,
                new_title: titleVal,
              }),
            });
            el("modalOrganize").classList.add("hidden");
            await loadTree(false, res.cluster_id || targetId);
          } else if (ctx.mode === "move-node") {
            await apiJSON("/api/node/move", {
              method: "POST",
              body: JSON.stringify({
                node_id: ctx.nodeId,
                target_cluster_id: targetId,
              }),
            });
            el("modalOrganize").classList.add("hidden");
            await loadTree(false, targetId, ctx.nodeId);
          } else if (ctx.mode === "split-node") {
            const res = await apiJSON("/api/node/split", {
              method: "POST",
              body: JSON.stringify({
                node_id: ctx.nodeId,
                domain_group: grpVal,
                title: titleVal,
              }),
            });
            el("modalOrganize").classList.add("hidden");
            await loadTree(false, res.cluster_id, ctx.nodeId);
          } else if (ctx.mode === "rename-cluster") {
            await apiJSON("/api/cluster/rename", {
              method: "POST",
              body: JSON.stringify({
                cluster_id: ctx.clusterId,
                domain_group: grpVal,
                title: titleVal,
              }),
            });
            el("modalOrganize").classList.add("hidden");
            await loadTree(false, ctx.clusterId, state.activeNodeId);
          } else if (ctx.mode === "rename-group") {
            await apiJSON("/api/domain-group/rename", {
              method: "POST",
              body: JSON.stringify({
                old_group: ctx.oldGroup,
                new_group: grpVal,
              }),
            });
            el("modalOrganize").classList.add("hidden");
            await loadTree(false, state.activeClusterId, state.activeNodeId);
          } else if (ctx.mode === "create-cluster") {
            if (!grpVal) {
              alert("请输入一级分类名（例如：个人健康）");
              return;
            }
            const res = await apiJSON("/api/cluster/create", {
              method: "POST",
              body: JSON.stringify({
                domain_group: grpVal,
                title: titleVal,
              }),
            });
            el("modalOrganize").classList.add("hidden");
            await loadTree(false, res.cluster_id);
          } else if (ctx.mode === "rename-node") {
            if (!titleVal) {
              alert("条目标题不能为空");
              return;
            }
            await apiJSON("/api/node/rename", {
              method: "POST",
              body: JSON.stringify({
                node_id: ctx.nodeId,
                title: titleVal,
              }),
            });
            el("modalOrganize").classList.add("hidden");
            await loadTree(false, ctx.clusterId || state.activeClusterId, ctx.nodeId);
          }
        } catch (err) {
          alert("操作失败：" + err.message);
        }
      });
    }

    el("btnHomePortal").onclick = () => renderGreetingPortal("", state.tree);

    el("searchForm").addEventListener("submit", (ev) => {
      ev.preventDefault();
      triggerSearch(el("searchInput").value);
    });

    el("btnIncognito").onclick = () => {
      state.incognito = !state.incognito;
      el("btnIncognito").classList.toggle("active", state.incognito);
    };

    const setMode = (m) => {
      state.mode = m;
      el("btnModeEco").className = "mode-btn" + (m === "ECO" ? " active-eco" : "");
      el("btnModePro").className = "mode-btn" + (m === "PRO" ? " active-pro" : "");
    };
    el("btnModeEco").onclick = () => setMode("ECO");
    el("btnModePro").onclick = () => setMode("PRO");

    if (el("btnCopyMarkdown")) {
      el("btnCopyMarkdown").onclick = (ev) => copyCurrentViewMarkdown(ev);
    }
    el("btnExportDualSoulPDF").onclick = exportDualSoulPDF;
    el("btnOpenSettings").onclick = () => openSettingsModal("tabProviders");
    if (el("btnCreateClusterQuick")) {
      el("btnCreateClusterQuick").onclick = () => openOrganizeModal({ mode: "create-cluster" });
    }
    el("btnImportPackQuick").onclick = () => openSettingsModal("tabImportExport");
    if (el("btnOpenExploreHubsQuick")) {
      el("btnOpenExploreHubsQuick").onclick = () => openSettingsModal("tabExploreHubs");
    }
    if (el("btnAddHub")) {
      const submitNewHub = async () => {
        const inp = el("inputHubIndexURL");
        const u = (inp && inp.value || "").trim();
        if (!u) return setHubStatusMsg("请先粘贴静态 index.json 订阅链接", true);
        const btn = el("btnAddHub");
        btn.disabled = true;
        btn.textContent = "拉取校验中…";
        setHubStatusMsg("正在拉取并校验 AnchorHub/1.0 订阅索引...");
        try {
          const res = await apiJSON("/api/hubs", {
            method: "POST",
            body: JSON.stringify({ index_url: u }),
          });
          state.trustedHubs = res.hubs || [];
          state.importedPackStates = res.pack_states || {};
          if (res.hub && res.hub.hub_id) {
            state.selectedHubFilterId = res.hub.hub_id;
          }
          if (inp) inp.value = "";
          const pLen = (res.hub && res.hub.cached_index && res.hub.cached_index.packs || []).length;
          setHubStatusMsg(`✓ 已订阅「${res.hub.hub_title}」（发现 ${pLen} 个可拉取意图簇）`);
          renderExploreHubsTab();
        } catch (err) {
          setHubStatusMsg("添加订阅源失败：" + err.message, true);
        } finally {
          btn.disabled = false;
          btn.textContent = "添加订阅源";
        }
      };
      el("btnAddHub").onclick = submitNewHub;
      if (el("inputHubIndexURL")) {
        el("inputHubIndexURL").addEventListener("keydown", (ev) => {
          if (ev.key === "Enter") {
            ev.preventDefault();
            submitNewHub();
          }
        });
      }
    }
    if (el("btnRefreshAllHubs")) {
      el("btnRefreshAllHubs").onclick = () => refreshHubByID("", "");
    }
    if (el("inputHubPackFilter")) {
      el("inputHubPackFilter").addEventListener("input", (ev) => {
        state.hubPackFilterQuery = ev.target.value || "";
        renderExploreHubsTab();
      });
    }

    document.querySelectorAll(".tab-btn").forEach((btn) => {
      btn.onclick = () => switchSettingsTab(btn.dataset.tab);
    });
    document.querySelectorAll("[data-close]").forEach((btn) => {
      btn.onclick = () => el(btn.dataset.close).classList.add("hidden");
    });

    el("btnSaveProviders").onclick = async () => {
      const wrap = el("providersConfigList");
      wrap.querySelectorAll("input[data-idx]").forEach((inp) => {
        const idx = Number(inp.dataset.idx);
        const f = inp.dataset.field;
        if (f === "enabled") state.providers[idx].enabled = inp.checked;
        else if (f === "timeout_sec") {
          const n = parseInt(inp.value, 10);
          state.providers[idx].timeout_sec = Number.isFinite(n) ? Math.min(600, Math.max(30, n)) : 180;
        } else state.providers[idx][f] = inp.value.trim();
      });
      wrap.querySelectorAll('input[name="adjudicatorRadio"]').forEach((rad) => {
        const idx = Number(rad.dataset.idx);
        state.providers[idx].is_adjudicator = rad.checked;
      });
      await apiJSON("/api/providers", {
        method: "POST",
        body: JSON.stringify(state.providers),
      });
      await loadProviders();
      el("modalSettings").classList.add("hidden");
    };

    el("fileImportPack").addEventListener("change", async (ev) => {
      const f = ev.target.files && ev.target.files[0];
      if (!f) return;
      const fd = new FormData();
      fd.append("file", f);
      const res = await fetch("/api/import/file", { method: "POST", body: fd });
      const data = await res.json();
      if (!res.ok) {
        alert("导入失败：" + (data.error || res.status));
        return;
      }
      el("modalSettings").classList.add("hidden");
      await loadTree(false, data.cluster_id);
    });

    el("btnImportURL").onclick = async () => {
      const u = el("inputGistURL").value.trim();
      if (!u) return;
      try {
        const data = await apiJSON("/api/import/url", { method: "POST", body: JSON.stringify({ url: u }) });
        el("modalSettings").classList.add("hidden");
        await loadTree(false, data.cluster_id);
      } catch (e) {
        alert("URL 导入失败：" + e.message);
      }
    };

    if (el("btnExportCurrentMD")) {
      el("btnExportCurrentMD").onclick = () => {
        if (!state.activeClusterId) return alert("请先选择一个意图簇");
        exportMarkdownByParams({ clusterId: state.activeClusterId });
      };
    }
    el("btnExportCurrentJSON").onclick = () => {
      if (!state.activeClusterId) return alert("请先选择一个意图簇");
      window.open(`/api/export/anchor-json?cluster_id=${encodeURIComponent(state.activeClusterId)}`, "_blank");
    };

    el("btnExportPrivateBackup").onclick = () => {
      if (!confirm("注意：私人全量冷备包含您的完整意图画像与待定词池，严禁作为公开攻略分享给他人！确定导出个人备份吗？")) return;
      window.open("/api/export/private-backup", "_blank");
    };

    el("btnBrowserColdStart").onclick = async () => {
      const box = el("browserKeywordsChecklist");
      box.innerHTML = "正在通过只读临时快照扫描本地浏览器搜索词...";
      el("modalBrowserHist").classList.remove("hidden");
      try {
        const data = await apiJSON("/api/browser-history/preview");
        const items = data.keywords || [];
        if (!items.length) {
          box.innerHTML = '<div style="grid-column:1/-1;color:#64748B;">未在默认浏览器路径检出最近 90 天公开搜索引擎查询词（或当前处于沙盒隔离环境）。</div>';
          return;
        }
        box.innerHTML = items.map((it) => `
          <label style="display:flex;align-items:center;gap:6px;font-size:12.5px;">
            <input type="checkbox" class="bh-chk" value="${esc(it.query)}" checked />
            <span>[${esc(it.engine)}] ${esc(it.query)}</span>
          </label>
        `).join("");
      } catch (e) {
        box.innerHTML = "扫描提示：" + esc(e.message);
      }
    };

    el("btnConfirmColdStart").onclick = async () => {
      const selected = Array.from(document.querySelectorAll(".bh-chk:checked")).map((c) => c.value);
      await apiJSON("/api/browser-history/commit", {
        method: "POST",
        body: JSON.stringify({ keywords: selected }),
      });
      el("modalBrowserHist").classList.add("hidden");
      alert(`已将 ${selected.length} 个经您确认的搜索词导入本地种子池。`);
    };

    el("btnOpenLanSync").onclick = () => {
      el("lanSyncResultMsg").textContent = "";
      el("modalLanSync").classList.remove("hidden");
    };

    const stopSyncSession = async () => {
      if (state.peerPollTimer) {
        clearInterval(state.peerPollTimer);
        state.peerPollTimer = null;
      }
      if (state.syncListening) {
        await apiJSON("/api/lan-sync/stop", { method: "POST" }).catch(() => {});
        state.syncListening = false;
      }
      el("btnToggleSyncListen").textContent = "开启本机等待发现";
      el("localListenBanner").classList.add("hidden");
    };

    el("btnCloseLanSync").onclick = async () => {
      await stopSyncSession();
      el("modalLanSync").classList.add("hidden");
    };

    el("btnToggleSyncListen").onclick = async () => {
      if (state.syncListening) {
        await stopSyncSession();
        return;
      }
      const pwd = el("inputSyncPassword").value.trim();
      if (!pwd) return alert("请先输入双端一致的同步口令");
      const res = await apiJSON("/api/lan-sync/start", {
        method: "POST",
        body: JSON.stringify({ password: pwd }),
      });
      state.syncListening = true;
      el("btnToggleSyncListen").textContent = "停止监听并关闭端口";
      const banner = el("localListenBanner");
      banner.classList.remove("hidden");
      banner.textContent = `✓ 本机临时加密端口已就绪：${(res.local_ips || ["127.0.0.1"]).join(" / ")} : ${res.tcp_port}（输错 3 次口令自动熔断销毁）`;
      refreshDiscoveredPeers();
      state.peerPollTimer = setInterval(refreshDiscoveredPeers, 2000);
    };

    el("btnRefreshPeers").onclick = refreshDiscoveredPeers;

    el("btnConnectPeerSync").onclick = async () => {
      const addr = el("inputManualPeerAddr").value.trim();
      const pwd = el("inputSyncPassword").value.trim();
      if (!addr || !pwd) return alert("请输入对端 IP:端口 与同步口令");
      await runPeerSync(addr, pwd);
    };
  }

  async function refreshDiscoveredPeers() {
    try {
      const data = await apiJSON("/api/lan-sync/peers");
      const box = el("discoveredPeersList");
      if (data.fused) {
        box.innerHTML = '<span style="color:#DC2626;font-weight:700;">⚠ 检测到连续 3 次错误口令尝试，本机临时同步会话已自动熔断关闭！</span>';
        return;
      }
      const peers = data.peers || [];
      if (!peers.length) {
        box.textContent = "正在扫描同一局域网内的 AnchorSeek (Windows / Mac / Linux / Android)...";
        return;
      }
      box.innerHTML = "";
      peers.forEach((p) => {
        const row = document.createElement("div");
        row.className = "peer-row";
        const addr = `${p.ip}:${p.tcp_port}`;
        row.innerHTML = `<span><strong>${esc(p.device_name)}</strong> (${esc(p.platform)}) · <code>${esc(addr)}</code></span><button type="button" class="mini-tool-btn">直连同步</button>`;
        row.querySelector("button").onclick = () => {
          el("inputManualPeerAddr").value = addr;
          runPeerSync(addr, el("inputSyncPassword").value.trim());
        };
        box.appendChild(row);
      });
    } catch (_) {}
  }

  async function runPeerSync(addr, pwd) {
    const msg = el("lanSyncResultMsg");
    msg.style.color = "#4F46E5";
    msg.textContent = "正在执行 X25519 密钥协商与 ULID 双向增量合并...";
    try {
      const res = await apiJSON("/api/lan-sync/connect", {
        method: "POST",
        body: JSON.stringify({
          target_addr: addr,
          password: pwd,
          force_clone: el("chkForceClone").checked,
        }),
      });
      msg.style.color = "#059669";
      msg.textContent = `✓ 与「${res.peer_name}」双向加密同步完成：合并意图簇 ${res.merged_clusters} 个、节点 ${res.merged_nodes} 条、模型配置 ${res.synced_providers} 项`;
      await Promise.all([loadProviders(), loadTree(false)]);
    } catch (e) {
      msg.style.color = "#DC2626";
      msg.textContent = "同步失败：" + e.message;
    }
  }

  function isSafeHttpURL(s) {
    if (!s || typeof s !== "string") return false;
    const t = s.trim();
    if (!/^https?:\/\//i.test(t)) return false;
    try {
      const u = new URL(t);
      return u.protocol === "http:" || u.protocol === "https:";
    } catch (_) {
      return false;
    }
  }

  // Safely decode contiguous %XX UTF-8 runs even inside truncated or malformed strings
  function safeDecodePercentRuns(str) {
    if (str == null) return "";
    const s = String(str);
    if (!s.includes("%")) return s;
    try {
      return decodeURIComponent(s);
    } catch (_) {
      return s.replace(/(?:%[0-9A-Fa-f]{2})+/g, (seq) => {
        try {
          return decodeURIComponent(seq);
        } catch (_) {
          // Strip leading incomplete UTF-8 continuation bytes if truncated at left boundary
          for (let cut = 3; cut < seq.length; cut += 3) {
            try {
              return seq.slice(0, cut) + decodeURIComponent(seq.slice(cut));
            } catch (_) {}
          }
          return seq;
        }
      });
    }
  }

  function extractShortHost(u) {
    if (!u) return "";
    try {
      return new URL(u).hostname.replace(/^www\./i, "");
    } catch (_) {
      return safeDecodePercentRuns(u);
    }
  }

  // Compact table URL formatter: decodes percent-encoded CJK paths (%E4%BA%8C...pdf) and caps display width <= 32 chars
  function formatCompactDisplayURL(u) {
    if (!u) return { label: "", fullTitle: "" };
    try {
      const parsed = new URL(u);
      const host = parsed.hostname.replace(/^www\./i, "");
      const decPath = safeDecodePercentRuns(parsed.pathname || "");
      const decSearch = parsed.search ? safeDecodePercentRuns(parsed.search) : "";
      const fullTitle = `${parsed.protocol}//${host}${decPath}${decSearch}`;

      if (!decPath || decPath === "/") {
        return { label: host, fullTitle };
      }
      const combined = host + decPath;
      if (combined.length <= 28) {
        return { label: combined, fullTitle };
      }
      const segs = decPath.split("/").filter(Boolean);
      const tail = segs.length > 0 ? segs[segs.length - 1] : "";
      if (segs.length >= 2 && (host + "/…/" + tail).length <= 32) {
        return { label: host + "/…/" + tail, fullTitle };
      }
      if (tail) {
        const prefix = segs.length >= 2 ? (host + "/…/") : (host + "/");
        const budget = Math.max(8, 31 - prefix.length);
        const shortTail = tail.length > budget ? (tail.slice(0, budget) + "…") : tail;
        return { label: prefix + shortTail, fullTitle };
      }
      return { label: combined.slice(0, 31) + "…", fullTitle };
    } catch (_) {
      const dec = safeDecodePercentRuns(u);
      return {
        label: dec.length > 32 ? (dec.slice(0, 31) + "…") : dec,
        fullTitle: dec,
      };
    }
  }

  function getCellPlainText(row, colName, cIdx) {
    const rawCell = row.cells && row.cells[colName];
    const c = (rawCell && typeof rawCell === "object") ? rawCell : (rawCell != null ? { val: String(rawCell) } : {});
    if (cIdx === 0) {
      if (c.diff && c.diff.length) return c.diff[0].v || "";
      return safeDecodePercentRuns((c.val && String(c.val).trim()) || row.entity || "");
    }
    if (colName === "官网" || colName.toLowerCase() === "url") {
      return safeDecodePercentRuns((row.url && String(row.url).trim()) || (c.val && String(c.val).trim()) || "");
    }
    if (c.diff && c.diff.length) return c.diff[0].v || "";
    return c.val != null ? safeDecodePercentRuns(String(c.val)) : "";
  }

  document.addEventListener("DOMContentLoaded", bootstrap);
})();
