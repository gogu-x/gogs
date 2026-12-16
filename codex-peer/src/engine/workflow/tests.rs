use super::*;
use crate::server::task_json;
use serde_json::json;

fn outcome(v: Value) -> TurnResult {
    TurnResult {
        reply: format!("PEER_WORK {v}"),
        ..Default::default()
    }
}

#[test]
fn skill_can_deliver_in_one_turn_or_change_course() {
    assert!(Flow::start("讨论 PEER_WORK {}", "x").unwrap().is_none());
    assert!(Flow::start("PEER_WORK {\"action\":\"continue\",\"plan\":\"私有\"}", "x").is_err());
    assert!(Flow::start("PEER_WORK {", "x").is_err());
    let start = outcome(json!({"action":"start","progress":"改值并回读","plan":"私有安排","brief":"调整配置"}));
    let mut f = Flow::start(&start.reply, "x").unwrap().unwrap();
    let done = outcome(json!({"action":"done","passed":true,"evidence":"回读验证成功","report":"已修改"}));
    assert_eq!(f.clone().advance(&done).unwrap(), ("done", Some("已修改".into())));
    for label in ["确认旧版兼容性", "调整导出定义", "重新核对默认值", "调整导出定义"] {
        let v = outcome(json!({"action":"continue","evidence":"内部依据","progress":label,"plan":"新安排"}));
        assert_eq!(f.advance(&v).unwrap().0, "queued");
        assert_eq!(f.stage, label);
        let view = f.public(&Task::default());
        assert_eq!(view["progress"], label);
        assert!(!view.to_string().contains("新安排"));
        assert!(!view.to_string().contains("内部依据"));
    }
    assert_eq!(f.advance(&done).unwrap().0, "done");
}

#[test]
fn malformed_or_unverified_delivery_is_not_accepted() {
    let mut f = Flow::new("x".into());
    assert!(f.advance(&TurnResult::default()).is_err());
    for value in [
        json!({"action":"done","passed":false,"evidence":"失败","report":"成功"}),
        json!({"action":"done","passed":true,"report":"未检查"}),
        json!({"action":"continue","evidence":"缺少下一轮说明"}),
        json!({"action":"done","passed":true,"evidence":"没有报告"}),
        json!({"action":"execute","evidence":"不支持的动作"}),
    ] {
        assert!(f.advance(&outcome(value)).is_err());
    }
    assert_eq!(
        f.advance(&outcome(json!({"action":"blocked","evidence":"缺少环境"})))
            .unwrap()
            .0,
        "blocked"
    );
}

#[test]
fn old_question_keeps_private_session_context() {
    let legacy = json!({"stage":"test","brief":"旧版任务","revision":8,"identity":"private",
        "question":{"id":"qid","text":"范围？","options":["仅测试"]},"answers":[],
        "history":[{"at":1.0,"stage":"review","note":"已完成审计"}],
        "turns":5,"repairs":1,"updated":1.0,"audited":true,"tested":false});
    let mut f: Flow = serde_json::from_value(legacy).unwrap();
    f.answer("qid", "仅测试").unwrap();
    let t = Task {
        flow: Some(f),
        ..Default::default()
    };
    let prompt = crate::skill::prompt(&t, 50).unwrap();
    let data: Value = serde_json::from_str(prompt.lines().last().unwrap()).unwrap();
    assert_eq!(data["event"], "resume");
    assert_eq!(data["progress"], "test");
    assert_eq!(data["answers"][0][1], "仅测试");
    assert_eq!(data["recent"][1]["note"], "已完成审计");
    assert!(data.get("identity").is_none());
}

#[test]
fn restart_and_conflicting_writes_preserve_pending_decisions() {
    let store = Store::open(std::path::Path::new(":memory:")).unwrap();
    let mut t = Task {
        id: "t".into(),
        status: "running".into(),
        flow: Some(Flow::new("private".into())),
        ..Default::default()
    };
    store.create_task(&t).unwrap();
    store.save_step(&mut t, "running").unwrap();
    assert!(!store.cancel_ordinary("t").unwrap());
    store.fail_stale_tasks().unwrap();
    assert!(store.save_step(&mut t, "running").is_err());
    let mut t = store.get_task("t").unwrap().unwrap();
    assert_eq!(t.status, "blocked");
    t.flow.as_mut().unwrap().ask("名称？".into(), vec![]).unwrap();
    t.status = "waiting_confirmation".into();
    store.save_step(&mut t, "blocked").unwrap();
    let waiting = task_json(&t);
    store.fail_stale_tasks().unwrap();
    let mut other = store.get_task("t").unwrap().unwrap();
    assert_eq!(waiting, task_json(&other));
    let qid = waiting["question"]["id"].as_str().unwrap();
    for candidate in [&mut t, &mut other] {
        candidate.flow.as_mut().unwrap().answer(qid, "工具").unwrap();
        candidate.status = "queued".into();
    }
    store.save_step(&mut t, "waiting_confirmation").unwrap();
    assert!(store.save_step(&mut other, "waiting_confirmation").is_err());
    assert_eq!(store.queued_steps().unwrap().len(), 1);
    store.follow_pending("a", "t").unwrap();
    assert!(store.progress(false).unwrap().is_empty());
    assert_eq!(store.progress(true).unwrap().len(), 1);
    store.remember_progress("a", &task_json(&t)).unwrap();
    store.stop_pending("a", "t").unwrap();
    store.remember_progress("a", &waiting).unwrap();
    assert_eq!(store.progress(true).unwrap()[0].2["status"], "queued");
}

#[cfg(unix)]
#[test]
fn ordinary_chat_to_private_execution_and_repair() {
    use std::os::unix::fs::PermissionsExt;
    let dir = tempfile::tempdir().unwrap();
    let script = dir.path().join("mock-kiro");
    std::fs::write(&script,r#"#!/usr/bin/env python3
import sys,json,uuid,pathlib
def emit(v):print(json.dumps(v),flush=True)
for line in sys.stdin:
 v=json.loads(line)
 method=v.get("method")
 if method=="initialize":emit({"id":1,"result":{}})
 if method in ("session/new","session/load"):
  sid=v["params"].get("sessionId",str(uuid.uuid4()))
  emit({"id":2,"result":{"sessionId":sid,"modes":{"currentModeId":"codex-peer-workspace"}}})
 if method=="session/prompt":
  text=v["params"]["prompt"][0]["text"]
  data=json.loads(text.splitlines()[-1])
  if data["event"]=="request":
   if data["message"]=="普通问题":res=None
   elif "改堆叠" in data["message"]:res=dict(action="start",progress="修改并回读",plan="直接修改",brief="堆叠")
   else:res=dict(action="start",brief="开发GM工具",progress="核对需求",plan="确认开放范围")
  elif data["brief"]=="堆叠":
   res=dict(action="done",passed=True,evidence="核对并回读",report="已调整堆叠")
  elif data["brief"]!="开发GM工具":
   res=dict(action="blocked",evidence="缺失上下文")
  elif not data["answers"]:
   res=dict(action="question",question="开放范围？",options=["仅测试服","全部"])
  elif data["plan"]=="确认开放范围":
   assert data["answers"][-1][1]=="仅测试服"
   res=dict(action="continue",progress="检查跨服影响",plan="新增一次校验",evidence="内部细节")
  elif data["plan"]=="新增一次校验":
   res=dict(action="continue",progress="修复并验证",plan="修复并复查",evidence="未通过")
  else:
   assert data["plan"]=="修复并复查"
   res=dict(action="done",passed=True,evidence="已修复并校验",report="验证通过")
  reply="PEER_WORK "+json.dumps(res) if res else "普通回复"
  emit({"method":"session/update","params":{"sessionId":sid,"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":reply}}}})
  emit({"id":3,"result":{"stopReason":"end_turn"}})
"#).unwrap();
    std::fs::set_permissions(&script, std::fs::Permissions::from_mode(0o700)).unwrap();
    let mut cfg = Config {
        name: "demo".into(),
        codex_bin: "/missing/codex".into(),
        desktop_notify: false,
        kiro_bin: script.display().to_string(),
        default_backend: "kiro".into(),
        allowed_dirs: vec![dir.path().display().to_string()],
        ..Default::default()
    };
    cfg.enable_local().unwrap();
    cfg.peers.get_mut("demo").unwrap().allow_write = true;
    let e = Engine::new(
        Arc::new(RwLock::new(cfg)),
        Arc::new(Store::open(std::path::Path::new(":memory:")).unwrap()),
    );
    e.approvals.attach(eframe::egui::Context::default());
    let wait = |id: &str, status: &str| {
        let end = Instant::now() + Duration::from_secs(10);
        loop {
            let t = e.task_for_peer("demo", id).unwrap();
            if t.status == status {
                break t;
            }
            assert!(
                Instant::now() < end && !t.is_finished() && t.status != "blocked",
                "{t:?}"
            );
            std::thread::sleep(Duration::from_millis(10));
        }
    };
    let first = e
        .submit(
            "demo",
            AskRequest {
                message: "普通问题".into(),
                ..Default::default()
            },
        )
        .unwrap();
    let normal = wait(&first.id, "done");
    assert_eq!(task_json(&normal)["reply"], "普通回复");
    let req = |tid| AskRequest {
        thread_id: tid,
        message: "你自行决定".into(),
        write: true,
        ..Default::default()
    };
    let id = e.submit("demo", req(normal.thread_id.clone())).unwrap().id;
    let t = wait(&id, "waiting_confirmation");
    assert_ne!(normal.thread_id, t.thread_id);
    assert_eq!(e.submit("demo", req(t.thread_id.clone())).unwrap_err().0, 403);
    let v = task_json(&t);
    assert_eq!(task_json(&e.task_for_peer("demo", &id).unwrap()), v);
    for private in ["thread_id", "cwd", "commands", "files", "history", "identity", "error"] {
        assert!(v.get(private).is_none());
    }
    let qid = v["question"]["id"].as_str().unwrap();
    let rev = v["revision"].as_u64().unwrap();
    let answer = |who, q, r, a| e.answer_question(who, &id, q, r, a);
    assert_eq!(answer("other", qid, rev, "仅测试服").unwrap_err().0, 404);
    assert_eq!(answer("demo", qid, rev, "跳过检查").unwrap_err().0, 409);
    assert_eq!(answer("demo", "old", rev, "仅测试服").unwrap_err().0, 409);
    assert_eq!(answer("demo", qid, rev - 1, "仅测试服").unwrap_err().0, 409);
    answer("demo", qid, rev, "仅测试服").unwrap();
    assert_eq!(answer("demo", qid, rev, "全部").unwrap_err().0, 409);
    let done = wait(&id, "done");
    assert_eq!(t.thread_id, done.thread_id);
    assert_eq!(task_json(&done)["reply"], "验证通过");
    assert!(!task_json(&done).to_string().contains("内部细节"));
    let f = done.flow.unwrap();
    assert_eq!(f.turns, 4);
    assert_eq!(f.history.last().unwrap().stage, "修复并验证");
    assert!(f.history.iter().any(|event| event.stage == "检查跨服影响"));
    let simple = e
        .submit(
            "demo",
            AskRequest {
                message: "改堆叠".into(),
                write: true,
                ..Default::default()
            },
        )
        .unwrap();
    let result = wait(&simple.id, "done");
    assert_eq!(result.flow.unwrap().turns, 1);
    assert_eq!(result.reply.as_deref(), Some("已调整堆叠"));
    e.cfg
        .write()
        .unwrap()
        .peers
        .get_mut("demo")
        .unwrap()
        .inbound_token_sha256
        .clear();
    assert_eq!(e.task_for_peer("demo", &id).unwrap_err().0, 404);
    e.shutdown();
}
