const eventLabels = {
  temperature: "温度超标",
  delay: "配送延误",
  package_damage: "包装破损",
  shortage: "缺货少件",
};

const statusLabels = {
  pending: "待处理",
  pending_review: "待二审",
  approved: "已通过",
  rejected: "已驳回",
  more_info: "补充资料",
};

const actionLabels = {
  create: "创建申请",
  resolve_first: "一审处理",
  review_approve: "二审通过",
  review_reject: "二审否决",
  withdraw: "撤回",
};

const state = {
  claims: [],
  threshold: 5000,
};

const claimForm = document.querySelector("#claimForm");
const formMessage = document.querySelector("#formMessage");
const claimList = document.querySelector("#claimList");
const reviewList = document.querySelector("#reviewList");
const statusFilter = document.querySelector("#statusFilter");
const eventFilter = document.querySelector("#eventFilter");
const claimTemplate = document.querySelector("#claimTemplate");
const reviewTemplate = document.querySelector("#reviewTemplate");
const thresholdForm = document.querySelector("#thresholdForm");
const thresholdInput = document.querySelector("#thresholdInput");
const thresholdMessage = document.querySelector("#thresholdMessage");

document.querySelectorAll(".tab").forEach((tab) => {
  tab.addEventListener("click", () => {
    document.querySelectorAll(".tab").forEach((t) => t.classList.remove("active"));
    tab.classList.add("active");
    document.querySelectorAll(".tab-content").forEach((c) => (c.hidden = true));
    const target = tab.dataset.tab;
    const panelId = target === "main" ? "tabMain" : target === "review" ? "tabReview" : "tabConfig";
    document.querySelector(`#${panelId}`).hidden = false;
    if (target === "review") {
      loadReviewClaims();
    }
  });
});

claimForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const form = new FormData(claimForm);
  const payload = {
    shipmentNo: form.get("shipmentNo"),
    storeName: form.get("storeName"),
    contactName: form.get("contactName"),
    eventType: form.get("eventType"),
    temperatureCelsius: Number(form.get("temperatureCelsius")),
    requestedAmount: Number(form.get("requestedAmount")),
    description: form.get("description"),
  };

  setMessage("正在提交...", "");
  try {
    const response = await fetch("/api/claims", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    const result = await response.json();
    if (!response.ok) {
      throw new Error(result.error || "提交失败");
    }
    claimForm.reset();
    claimForm.elements.temperatureCelsius.value = "8.5";
    setMessage("赔付申请已创建。", "success");
    await loadClaims();
  } catch (error) {
    setMessage(error.message, "error");
  }
});

statusFilter.addEventListener("change", loadClaims);
eventFilter.addEventListener("change", loadClaims);

thresholdForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const value = Number(thresholdInput.value);
  if (value <= 0) {
    setThresholdMessage("阈值必须大于 0", "error");
    return;
  }
  try {
    const response = await fetch("/api/config/threshold", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ threshold: value }),
    });
    const result = await response.json();
    if (!response.ok) {
      throw new Error(result.error || "保存失败");
    }
    state.threshold = result.threshold;
    setThresholdMessage("阈值已保存。", "success");
  } catch (error) {
    setThresholdMessage(error.message, "error");
  }
});

async function loadClaims() {
  const query = new URLSearchParams();
  if (statusFilter.value) query.set("status", statusFilter.value);
  if (eventFilter.value) query.set("eventType", eventFilter.value);

  try {
    const response = await fetch(`/api/claims?${query.toString()}`);
    const result = await response.json();
    if (!response.ok) {
      throw new Error(result.error || "读取失败");
    }
    state.claims = result;
    renderClaims();
    renderSummary();
  } catch (error) {
    claimList.innerHTML = `<div class="empty">${escapeHTML(error.message)}</div>`;
  }
}

async function loadAllClaimsForSummary() {
  try {
    const response = await fetch("/api/claims");
    const result = await response.json();
    if (!response.ok) return;
    renderSummaryFromAll(result);
  } catch (_) {}
}

async function loadReviewClaims() {
  try {
    const response = await fetch("/api/claims?status=pending_review");
    const result = await response.json();
    if (!response.ok) {
      throw new Error(result.error || "读取失败");
    }
    renderReviewList(result);
  } catch (error) {
    reviewList.innerHTML = `<div class="empty">${escapeHTML(error.message)}</div>`;
  }
}

async function loadThreshold() {
  try {
    const response = await fetch("/api/config/threshold");
    const result = await response.json();
    if (response.ok) {
      state.threshold = result.threshold;
      thresholdInput.value = result.threshold;
    }
  } catch (_) {}
}

function renderClaims() {
  claimList.replaceChildren();
  if (state.claims.length === 0) {
    const empty = document.createElement("div");
    empty.className = "empty";
    empty.textContent = "暂无符合条件的赔付申请";
    claimList.append(empty);
    return;
  }

  state.claims.forEach((claim) => {
    const node = claimTemplate.content.firstElementChild.cloneNode(true);
    node.querySelector("h3").textContent = `${claim.shipmentNo} · ${claim.storeName}`;
    node.querySelector(".meta").textContent = `${eventLabels[claim.eventType]} · ${claim.contactName} · ${formatTime(claim.createdAt)}`;
    node.querySelector(".amount-block strong").textContent = formatMoney(claim.requestedAmount);
    node.querySelector(".amount-block small").textContent = "申诉金额";

    const status = node.querySelector(".status-pill");
    status.textContent = statusLabels[claim.status];
    status.classList.add(`status-${claim.status}`);

    const details = node.querySelector(".details");
    const detailItems = [
      detailItem("到货温度", `${claim.temperatureCelsius.toFixed(1)} C`),
      detailItem("处理状态", statusLabels[claim.status]),
      detailItem("赔付金额", formatMoney(claim.approvedAmount)),
      detailItem("处理说明", claim.handlerNote || "未处理"),
    ];
    details.append(...detailItems);

    const resolveForm = node.querySelector(".resolve-form");
    const withdrawForm = node.querySelector(".withdraw-form");
    const recordSection = node.querySelector(".record-section");

    if (claim.status === "pending") {
      resolveForm.hidden = false;
      withdrawForm.hidden = true;
      resolveForm.addEventListener("submit", (event) => resolveClaim(event, claim.id));
      resolveForm.elements.status.addEventListener("change", () => syncApprovedAmount(resolveForm));
      syncApprovedAmount(resolveForm);
    } else if (claim.status === "pending_review") {
      resolveForm.hidden = true;
      withdrawForm.hidden = false;
      withdrawForm.addEventListener("submit", (event) => withdrawClaim(event, claim.id));
    } else {
      resolveForm.hidden = true;
      withdrawForm.hidden = true;
    }

    recordSection.hidden = false;
    const toggleBtn = recordSection.querySelector(".toggle-records");
    const recordList = recordSection.querySelector(".record-list");
    toggleBtn.addEventListener("click", () => {
      if (recordList.hidden) {
        loadRecords(claim.id, recordList);
        recordList.hidden = false;
        toggleBtn.textContent = "操作记录 ▴";
      } else {
        recordList.hidden = true;
        toggleBtn.textContent = "操作记录 ▾";
      }
    });

    claimList.append(node);
  });
}

function renderReviewList(claims) {
  reviewList.replaceChildren();
  if (claims.length === 0) {
    const empty = document.createElement("div");
    empty.className = "empty";
    empty.textContent = "暂无待二审的赔付申请";
    reviewList.append(empty);
    return;
  }

  claims.forEach((claim) => {
    const node = reviewTemplate.content.firstElementChild.cloneNode(true);
    node.querySelector("h3").textContent = `${claim.shipmentNo} · ${claim.storeName}`;
    node.querySelector(".meta").textContent = `${eventLabels[claim.eventType]} · ${claim.contactName} · ${formatTime(claim.createdAt)}`;
    node.querySelector(".amount-block strong").textContent = formatMoney(claim.approvedAmount);

    const details = node.querySelector(".details");
    details.append(
      detailItem("到货温度", `${claim.temperatureCelsius.toFixed(1)} C`),
      detailItem("申诉金额", formatMoney(claim.requestedAmount)),
      detailItem("赔付金额", formatMoney(claim.approvedAmount)),
      detailItem("一审说明", claim.handlerNote || "无"),
    );

    const recordSection = node.querySelector(".record-section");
    recordSection.hidden = false;
    const toggleBtn = recordSection.querySelector(".toggle-records");
    const recordList = recordSection.querySelector(".record-list");
    toggleBtn.addEventListener("click", () => {
      if (recordList.hidden) {
        loadRecords(claim.id, recordList);
        recordList.hidden = false;
        toggleBtn.textContent = "操作记录 ▴";
      } else {
        recordList.hidden = true;
        toggleBtn.textContent = "操作记录 ▾";
      }
    });

    const reviewForm = node.querySelector(".review-form");
    const approveBtn = reviewForm.querySelector(".review-approve");
    const rejectBtn = reviewForm.querySelector(".review-reject");

    approveBtn.addEventListener("click", (event) => {
      event.preventDefault();
      submitReview(claim.id, "approve", "");
    });

    rejectBtn.addEventListener("click", (event) => {
      event.preventDefault();
      const rejectNote = reviewForm.elements.rejectNote.value.trim();
      if (!rejectNote) {
        alert("否决时必须填写否决说明");
        return;
      }
      submitReview(claim.id, "reject", rejectNote);
    });

    reviewList.append(node);
  });
}

async function resolveClaim(event, id) {
  event.preventDefault();
  const form = event.currentTarget;
  const status = form.elements.status.value;
  const payload = {
    status,
    approvedAmount: status === "approved" ? Number(form.elements.approvedAmount.value) : 0,
    handlerNote: form.elements.handlerNote.value,
  };

  try {
    const response = await fetch(`/api/claims/${encodeURIComponent(id)}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    const result = await response.json();
    if (!response.ok) {
      throw new Error(result.error || "处理失败");
    }
    if (result.status === "pending_review") {
      setMessage("赔付金额超过阈值，申请已进入待二审。", "success");
    } else {
      setMessage("处理结果已保存。", "success");
    }
    await loadClaims();
    loadAllClaimsForSummary();
  } catch (error) {
    setMessage(error.message, "error");
  }
}

async function withdrawClaim(event, id) {
  event.preventDefault();
  if (!confirm("确认撤回该申请？撤回后需重新处理。")) return;

  try {
    const response = await fetch(`/api/claims/${encodeURIComponent(id)}/withdraw`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
    });
    const result = await response.json();
    if (!response.ok) {
      throw new Error(result.error || "撤回失败");
    }
    setMessage("申请已撤回，可重新处理。", "success");
    await loadClaims();
    loadAllClaimsForSummary();
  } catch (error) {
    setMessage(error.message, "error");
  }
}

async function submitReview(id, action, rejectNote) {
  const confirmed = action === "approve"
    ? confirm("确认通过该赔付申请？")
    : true;
  if (!confirmed) return;

  try {
    const response = await fetch(`/api/claims/${encodeURIComponent(id)}/review`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ action, rejectNote }),
    });
    const result = await response.json();
    if (!response.ok) {
      throw new Error(result.error || "审批失败");
    }
    await loadReviewClaims();
    await loadClaims();
    loadAllClaimsForSummary();
  } catch (error) {
    alert(error.message);
  }
}

async function loadRecords(claimId, container) {
  container.replaceChildren();
  try {
    const response = await fetch(`/api/claims/${encodeURIComponent(claimId)}/records`);
    const result = await response.json();
    if (!response.ok) {
      container.textContent = "加载失败";
      return;
    }
    if (result.length === 0) {
      container.textContent = "暂无操作记录";
      return;
    }
    result.forEach((rec) => {
      const item = document.createElement("div");
      item.className = "record-item";
      item.innerHTML = `
        <span>${escapeHTML(formatTime(rec.createdAt))}</span>
        <span class="record-action">${escapeHTML(actionLabels[rec.action] || rec.action)}</span>
        <span class="record-note">${escapeHTML(rec.note)}</span>
      `;
      container.append(item);
    });
  } catch (_) {
    container.textContent = "加载失败";
  }
}

function syncApprovedAmount(form) {
  const approved = form.elements.status.value === "approved";
  form.elements.approvedAmount.disabled = !approved;
  form.elements.approvedAmount.required = approved;
  if (!approved) {
    form.elements.approvedAmount.value = "";
  }
}

function renderSummary() {
  const allClaims = state.claims;
  const pending = allClaims.filter((c) => c.status === "pending").length;
  const review = allClaims.filter((c) => c.status === "pending_review").length;
  const approvedAmount = allClaims.reduce((sum, c) => sum + c.approvedAmount, 0);
  document.querySelector("#totalCount").textContent = String(allClaims.length);
  document.querySelector("#pendingCount").textContent = String(pending);
  document.querySelector("#reviewCount").textContent = String(review);
  document.querySelector("#approvedAmount").textContent = formatMoney(approvedAmount);
}

function renderSummaryFromAll(allClaims) {
  const pending = allClaims.filter((c) => c.status === "pending").length;
  const review = allClaims.filter((c) => c.status === "pending_review").length;
  const approvedAmount = allClaims.reduce((sum, c) => sum + c.approvedAmount, 0);
  document.querySelector("#totalCount").textContent = String(allClaims.length);
  document.querySelector("#pendingCount").textContent = String(pending);
  document.querySelector("#reviewCount").textContent = String(review);
  document.querySelector("#approvedAmount").textContent = formatMoney(approvedAmount);
}

function detailItem(label, value) {
  const item = document.createElement("span");
  const title = document.createElement("strong");
  title.textContent = label;
  item.append(title, document.createTextNode(value));
  return item;
}

function formatMoney(value) {
  return new Intl.NumberFormat("zh-CN", {
    style: "currency",
    currency: "CNY",
    maximumFractionDigits: 2,
  }).format(value || 0);
}

function formatTime(value) {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return new Intl.DateTimeFormat("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  }).format(date);
}

function setMessage(text, type) {
  formMessage.textContent = text;
  formMessage.className = `message ${type || ""}`.trim();
}

function setThresholdMessage(text, type) {
  thresholdMessage.textContent = text;
  thresholdMessage.className = `message ${type || ""}`.trim();
}

function escapeHTML(value) {
  return value.replace(/[&<>"']/g, (char) => {
    const replacements = {
      "&": "&amp;",
      "<": "&lt;",
      ">": "&gt;",
      '"': "&quot;",
      "'": "&#039;",
    };
    return replacements[char];
  });
}

loadClaims();
loadThreshold();
loadAllClaimsForSummary();
