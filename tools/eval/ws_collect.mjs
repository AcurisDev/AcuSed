// 실행 중인 엔진(--web)에 붙어 최근 기록 + N초 실시간 프레임을 요약한다 (027, history/027 §플레이북).
// 모니터를 보던 사용자가 "이상하다"고 할 때, 엔진이 실제로 무엇을 들었는지 바로 확인하는 용도.
//   node tools/eval/ws_collect.mjs ws://127.0.0.1:8080/ws 25
// Node 22+ (전역 WebSocket) 필요.
const [url, secs] = [process.argv[2] || "ws://127.0.0.1:8080/ws", +(process.argv[3] || 20)];
const ws = new WebSocket(url);
const frames = [];
ws.onmessage = (ev) => {
  const d = JSON.parse(ev.data);
  for (const m of Array.isArray(d) ? d : [d]) frames.push(m);
};
setTimeout(() => {
  ws.close();
  const top = {}, cats = {}, sev = [];
  for (const m of frames) {
    if (m.type === "yamnet_scores") for (const [k, v] of m.top_scores.slice(0, 3)) if (v >= 0.1) top[k] = (top[k] || 0) + 1;
    if (m.type === "class_event" && (m.new_state === "ONSET" || m.new_state === "ACTIVE")) cats[`${m.category}:${m.label}`] = (cats[`${m.category}:${m.label}`] || 0) + 1;
    if (m.type === "severity_change") sev.push(`${m.prev_level}->${m.new_level}(${m.aggregate_score.toFixed(2)}) [${Object.keys(m.active_categories).join(",")}]`);
  }
  const sort = (o) => Object.entries(o).sort((a, b) => b[1] - a[1]);
  console.log("상위3 라벨 빈도:", sort(top).slice(0, 18).map(([k, v]) => `${k}:${v}`).join(" | "));
  console.log("\n이벤트(ONSET/ACTIVE):", sort(cats).slice(0, 20).map(([k, v]) => `${k}:${v}`).join(" | "));
  console.log("\n위험 단계 변화(최근):");
  for (const s of sev.slice(-12)) console.log("  " + s);
  process.exit(0);
}, secs * 1000);
