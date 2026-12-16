use super::*;
use serde_json::json;

fn fixture(write: bool) -> (tempfile::TempDir, Arc<Turn>) {
    let dir = tempfile::tempdir().unwrap();
    let cwd = dunce::canonicalize(dir.path()).unwrap().display().to_string();
    let task = Task {
        id: "one".into(),
        peer: "local".into(),
        message: "检查状态".into(),
        backend: "codex".into(),
        cwd: cwd.clone(),
        sandbox: if write { "workspace-write" } else { "read-only" }.into(),
        status: "running".into(),
        ..Default::default()
    };
    let mut config = Config {
        name: "local".into(),
        allowed_dirs: vec![cwd],
        desktop_notify: false,
        ..Default::default()
    };
    config.enable_local().unwrap();
    let peer = config.peers.get_mut("local").unwrap();
    peer.allow_write = write;
    let identity = peer.inbound_token_sha256.clone();
    let store = Arc::new(Store::open(Path::new(":memory:")).unwrap());
    store.create_task(&task).unwrap();
    let hub = Arc::new(Hub::default());
    hub.attach(egui::Context::default());
    let turn = Turn::new(hub, store, Arc::new(RwLock::new(config)), &task, identity);
    (dir, turn)
}
fn decide(t: &Turn, d: Decision) {
    let p = t.hub.front().unwrap().0;
    t.hub.decide(p.id, d);
}
fn status(t: &Turn) -> String {
    t.store.get_task(&t.task.id).unwrap().unwrap().status
}

#[test]
fn same_is_exact_and_task_scoped_with_revalidation() {
    let (_d, t) = fixture(false);
    let op = |cmd: &str| command(cmd, &t.task.cwd, json!({"command":cmd})).unwrap();
    let mut first = t.ask(op("git status"), "");
    assert_eq!(status(&t), "waiting_approval");
    decide(&t, Decision::Same);
    assert_eq!(first.poll(), Some(true));
    assert_eq!(status(&t), "running");
    assert_eq!(t.ask(op("git status"), "").poll(), Some(true));
    let mut second = t.ask(op("git branch -a"), "");
    assert_eq!(second.poll(), None);
    decide(&t, Decision::Deny);
    assert_eq!(second.poll(), Some(false));
    let next = Turn::new(
        t.hub.clone(),
        t.store.clone(),
        t.cfg.clone(),
        &t.task,
        t.identity.clone(),
    );
    let mut third = next.ask(op("git status"), "");
    assert_eq!(third.poll(), None);
    t.cfg.write().unwrap().peers.clear();
    decide(&t, Decision::Once);
    assert_eq!(third.poll(), Some(false));
    assert_eq!(t.ask(op("git status"), "").poll(), Some(false));
    assert_eq!(t.store.approval_log("one").unwrap().len(), 5);
}

#[test]
fn timeout_cancel_and_headless_fail_closed() {
    let (_d, t) = fixture(false);
    let make = || t.ask(Operation::new(Kind::Network, json!({"host":"example.test"})), "");
    let mut ticket = make();
    let old = t.hub.front().unwrap().0.id;
    // 模拟计时结束后才处理界面回复。
    t.hub.decide(old, Decision::Once);
    Arc::get_mut(&mut ticket.pending.as_mut().unwrap().0).unwrap().deadline = Instant::now();
    assert_eq!(ticket.poll(), Some(false));
    assert!(t.store.approval_log("one").unwrap()[0].2.contains("超时"));
    let mut cancelled = make();
    t.hub.decide(old, Decision::Once);
    assert_eq!(cancelled.poll(), None);
    t.stop();
    assert!(t.hub.front().is_none());
    assert_eq!(cancelled.poll(), Some(false));
    assert_eq!(status(&t), "running");
    let (_d, headless) = fixture(false);
    headless.hub.close();
    assert_eq!(
        headless.ask(Operation::new(Kind::Network, Value::Null), "").poll(),
        Some(false)
    );
}

#[test]
fn readonly_and_workspace_limits() {
    let (_d, t) = fixture(false);
    for s in ["", "  ", "echo test\0"] {
        assert!(command(s, &t.task.cwd, json!({})).is_none());
    }
    for s in ["git -C .. status", "pwd && git -C .. status", "cd .. && git log"] {
        let op = command(s, &t.task.cwd, json!({"command":s})).unwrap();
        assert_eq!(t.ask(op, "").poll(), Some(false));
    }
    let root = Path::new(&t.task.cwd);
    assert!(inside(root, "new/file"));
    for p in ["../other", ".ssh/key", "test/../secret", ".git/config", ".env.local"] {
        assert!(!inside(root, p))
    }
    #[cfg(unix)]
    {
        std::os::unix::fs::symlink(root.parent().unwrap(), root.join("link")).unwrap();
        assert!(!inside(root, "link/new"));
    }
    assert_eq!(t.ask(Operation::new(Kind::Write, Value::Null), "").poll(), Some(false));
    t.cfg.write().unwrap().approvals.network = false;
    assert_eq!(
        t.ask(Operation::new(Kind::Network, Value::Null), "").poll(),
        Some(false)
    );
    assert!(t.hub.front().is_none());
}

#[test]
fn codex_parallel_permissions_and_retraction() {
    let (_d, t) = fixture(false);
    let mut c = CodexApprovals::default();
    let profile = json!({"fileSystem":{"read":[t.task.cwd]},"network":{"enabled":true}});
    let perm = json!({"method":"item/permissions/requestApproval","id":5,"params":{"threadId":"abc","turnId":"t","permissions":profile}});
    let net = json!({"method":"item/commandExecution/requestApproval","id":"net","params":{"threadId":"abc","turnId":"t","networkApprovalContext":{"host":"example.test","protocol":"https"}}});
    assert!(c.handle(&net, "abc", "other", Some(&t)).is_some());
    c.handle(&net, "abc", "t", Some(&t));
    c.handle(&perm, "abc", "t", Some(&t));
    assert_eq!(t.hub.front().unwrap().1, 2);
    c.handle(
        &json!({"method":"serverRequest/resolved","params":{"requestId":"net"}}),
        "abc",
        "t",
        Some(&t),
    );
    assert_eq!(status(&t), "waiting_approval");
    assert!(t.hub.front().unwrap().0.turn_scope);
    decide(&t, Decision::Once);
    assert_eq!(
        c.poll(),
        vec![json!({"id":5,"result":{"permissions":profile,"scope":"turn"}})]
    );
    assert_eq!(status(&t), "running");
    assert!(c.poll().is_empty());
}

#[test]
fn codex_file_change_needs_diff_and_both_write_grants() {
    let (_d, t) = fixture(true);
    let mut c = CodexApprovals::default();
    let start = json!({"method":"item/started","params":{"turnId":"t","item":{"type":"fileChange","id":"a","changes":[{"path":"sample.txt","kind":{"type":"add"},"diff":"example"}]}}});
    let req = json!({"id":"test","method":"item/fileChange/requestApproval","params":{"threadId":"abc","turnId":"t","itemId":"a"}});
    assert!(c.handle(&req, "abc", "t", Some(&t)).is_some());
    c.handle(&start, "abc", "t", Some(&t));
    c.handle(&req, "abc", "t", Some(&t));
    assert!(t.hub.front().unwrap().0.detail.contains("example"));
    decide(&t, Decision::Once);
    assert_eq!(c.poll()[0]["result"]["decision"], "accept");
    t.cfg.write().unwrap().peers.get_mut("local").unwrap().allow_write = false;
    c.handle(&req, "abc", "t", Some(&t));
    assert_eq!(c.poll()[0]["result"]["decision"], "decline");
}

#[test]
fn non_delete_commands_require_local_approval() {
    let (_d, t) = fixture(false);
    for cmd in [
        "git status && git log -1",
        "git log -10 | head -5",
        "git status; echo test",
        "git status --ignored",
        "git log --format='%h|%s'",
        "git log -1 --format=%h%x20%s >result",
        "git log -1 --format=%h%x20%s",
        "echo 'hello; rm sample.txt'",
        "grep \"rm\" file",
        "git log --grep=delete",
        "git branch new",
        "echo first\necho second",
        "ls -la",
        "rg -n '中文' src",
        "git clean -n",
        "git clean -nd",
        "command -v rm",
        "rm --help",
        "git rm --dry-run sample.txt",
        "git log -8 --date=iso --format=%h%x7c%H%x7c%an%x7c%ad%x7c%s",
        "git show --stat HEAD",
        "git show HEAD",
        "git show --stat 2a22cf50e",
        "git -C gs diff --stat HEAD",
    ] {
        let op = command(cmd, &t.task.cwd, json!({"command":cmd})).unwrap();
        let mut ticket = t.ask(op, "");
        assert_eq!(ticket.poll(), None);
        let (prompt, _) = t.hub.front().unwrap();
        assert!(prompt.command_preview.as_deref().unwrap().starts_with(cmd));
        decide(&t, Decision::Deny);
        assert_eq!(ticket.poll(), Some(false));
    }
}

#[test]
fn kiro_round_trip_uses_backend_option_ids() {
    let (_d, t) = fixture(false);
    let session = uuid::Uuid::new_v4().to_string();
    let input=[
        json!({"id":1,"result":{}}),
        json!({"id":2,"result":{"sessionId":session,"modes":{"currentModeId":"codex-peer-workspace"}}}),
        json!({"method":"session/update","params":{"sessionId":session,"update":{"sessionUpdate":"tool_call","toolCallId":"cmd","kind":"execute","rawInput":{"command":"git log -1 --format=%h%x20%s","working_dir":t.task.cwd}}}}),
        json!({"method":"session/request_permission","id":3,"params":{"sessionId":session,"toolCall":{"toolCallId":"cmd"},"options":[{"kind":"allow_always","optionId":"always"},{"kind":"allow_once","optionId":"single-xyz"},{"kind":"reject_once","optionId":"deny-1-lo"}]}}),
        json!({"method":"session/update","params":{"sessionId":session,"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ok"}}}}),
        json!({"id":3,"result":{"stopReason":"end_turn"}})
    ].iter().map(|v|format!("{v}\n")).collect::<String>();
    for (choice, expected) in [(Decision::Once, "single-xyz"), (Decision::Deny, "deny-1-lo")] {
        std::thread::scope(|s| {
            let h = s.spawn(|| {
                let mut out = Vec::new();
                let result = acp::converse(
                    input.as_bytes(),
                    &mut out,
                    Path::new(&t.task.cwd),
                    "query",
                    None,
                    Some(&t),
                    None,
                )
                .unwrap();
                assert_eq!(result.reply, "ok");
                let out = String::from_utf8(out).unwrap();
                serde_json::from_str::<Value>(out.lines().last().unwrap()).unwrap()
            });
            wait_prompt(&t);
            assert_eq!(status(&t), "waiting_approval");
            assert!(t.hub.front().unwrap().0.detail.contains("git log -1 --format=%h%x20%s"));
            decide(&t, choice);
            let reply = h.join().unwrap();
            assert_eq!(reply["result"]["outcome"]["optionId"], expected);
        });
    }
}

fn wait_prompt(t: &Turn) {
    let start = Instant::now();
    while t.hub.front().is_none() {
        if start.elapsed() > Duration::from_secs(3) {
            t.stop();
            panic!("未收到弹窗")
        }
        std::thread::sleep(Duration::from_millis(5));
    }
}

#[cfg(unix)]
#[test]
fn codex_stdio_reverse_request_before_turn_reply() {
    use std::os::unix::fs::PermissionsExt;
    let (dir, t) = fixture(false);
    let script = dir.path().join("mock-codex");
    // 同一数字 ID 同时用于 turn/start 和反向请求，验证读取线程不会被界面阻塞。
    std::fs::write(&script,r#"#!/usr/bin/env python3
import sys,json
def emit(v):print(json.dumps(v),flush=True)
for line in sys.stdin:
 m=json.loads(line)
 method=m.get('method')
 if method=='initialize':emit(dict(id=m['id'],result={}))
 if method in ['thread/start','thread/resume']:
  assert m['params']['approvalPolicy']=='on-request'
  emit(dict(id=m['id'],result=dict(thread=dict(id='thread'))))
 if method=='turn/start':
  i=m['id']
  emit(dict(id=i,method='item/commandExecution/requestApproval',params=dict(threadId='thread',turnId='turn',command='git status')))
  emit(dict(id=i,result=dict(turn=dict(id='turn'))))
 if 'result' in m:
  assert m['id']==i and m['result']['decision']=='accept'
  emit(dict(method='item/completed',params=dict(threadId='thread',item=dict(type='agentMessage',text='approved'))))
  emit(dict(method='turn/completed',params=dict(threadId='thread',turn=dict(id='turn',status='completed'))))
"#).unwrap();
    std::fs::set_permissions(&script, std::fs::Permissions::from_mode(0o700)).unwrap();
    let exec = crate::executor::Executor::new();
    let config = Config {
        codex_bin: script.display().to_string(),
        ..Default::default()
    };
    for tid in [None, Some("thread")] {
        std::thread::scope(|s| {
            let h = s.spawn(|| {
                exec.run_turn(
                    "one",
                    &config,
                    "codex",
                    "check",
                    dir.path(),
                    "read-only",
                    tid,
                    Duration::from_secs(4),
                    Some(t.clone()),
                )
            });
            wait_prompt(&t);
            decide(&t, Decision::Once);
            assert_eq!(h.join().unwrap().unwrap().reply, "approved");
        });
    }
    exec.shutdown();
}

#[test]
fn claude_only_approves_original_input_and_denies_write_on_readonly() {
    let (_d, t) = fixture(false);
    let input=[
        json!({"type":"control_response","response":{"subtype":"success","request_id":"peer-init"}}),
        json!({"type":"control_request","request_id":"a","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"git status"}}}),
        json!({"type":"control_request","request_id":"b","request":{"subtype":"can_use_tool","tool_name":"Edit","input":{"file_path":"file"}}}),
        json!({"type":"result","session_id":"test","result":"ok"}),
    ].iter().map(|v|format!("{v}\n")).collect::<String>();
    std::thread::scope(|s| {
        let h = s.spawn(|| {
            let mut out = Vec::new();
            let result = claude::converse(input.as_bytes(), &mut out, "check", &t).unwrap();
            assert_eq!(result.reply, "ok");
            String::from_utf8(out)
                .unwrap()
                .lines()
                .map(|line| serde_json::from_str::<Value>(line).unwrap())
                .collect::<Vec<_>>()
        });
        wait_prompt(&t);
        decide(&t, Decision::Once);
        let frames = h.join().unwrap();
        assert_eq!(frames[1]["message"]["content"], "check");
        assert_eq!(
            frames[2]["response"]["response"],
            json!({"behavior":"allow","updatedInput":{"command":"git status"}})
        );
        assert_eq!(frames[3]["response"]["response"]["behavior"], "deny");
    });
}

#[test]
fn agy_resume_restores_mode_and_model_before_approval() {
    let (_d, t) = fixture(false);
    let session = uuid::Uuid::new_v4().to_string();
    let config = Config {
        agy_extra_args: vec!["--model".into(), "sample".into()],
        ..Default::default()
    };
    let (agy, flags) = acp::Agy::build(&config, "read-only").unwrap();
    assert_eq!(flags[0], "acp");
    let input=[
        json!({"id":1,"result":{"protocolVersion":1}}),
        json!({"id":2,"result":{}}),
        json!({"id":4,"result":{}}),
        json!({"id":5,"result":{}}),
        json!({"method":"session/request_permission","id":6,"params":{"sessionId":session,"toolCall":{"kind":"execute","rawInput":{"CommandLine":"git diff","Cwd":t.task.cwd}},"options":[{"kind":"allow_once","optionId":"ok"}]}}),
        json!({"method":"session/update","params":{"sessionId":session,"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"done"}}}}),
        json!({"id":3,"result":{"stopReason":"end_turn"}}),
    ].iter().map(|v|format!("{v}\n")).collect::<String>();
    std::thread::scope(|s| {
        let h = s.spawn(|| {
            let mut out = Vec::new();
            let result = acp::converse(
                input.as_bytes(),
                &mut out,
                Path::new(&t.task.cwd),
                "check",
                Some(&session),
                Some(&t),
                Some(agy),
            )
            .unwrap();
            assert_eq!(result.reply, "done");
            String::from_utf8(out)
                .unwrap()
                .lines()
                .map(|line| serde_json::from_str::<Value>(line).unwrap())
                .collect::<Vec<_>>()
        });
        wait_prompt(&t);
        decide(&t, Decision::Once);
        let frames = h.join().unwrap();
        assert_eq!(frames[1]["method"], "session/load");
        assert_eq!(frames[2]["params"]["value"], "sample");
        assert_eq!(frames[3]["params"]["modeId"], "plan");
        assert_eq!(frames[4]["method"], "session/prompt");
        assert_eq!(frames[5]["result"]["outcome"]["optionId"], "ok");
    });
}

#[test]
fn elapsed_excludes_overlapping_intervals_only_once_and_restart_fails_closed() {
    let (_d, t) = fixture(false);
    let start = Instant::now();
    let first = t.ask(Operation::new(Kind::Read, Value::Null), "");
    let second = t.ask(Operation::new(Kind::Network, Value::Null), "");
    let baseline = t.elapsed(start);
    std::thread::sleep(Duration::from_millis(30));
    drop(first);
    assert_eq!(status(&t), "waiting_approval");
    assert!(t.elapsed(start) < baseline + Duration::from_millis(10));
    t.store.fail_stale_tasks().unwrap();
    drop(second);
    assert_eq!(status(&t), "error");
}

#[test]
fn approval_followup_preserves_first_message_and_counts_once() {
    let (_d, t) = fixture(false);
    t.store.track_outbound("peer", "id", "initial message").unwrap();
    for _ in 0..3 {
        t.store.record_outbound("peer", "id", "thread").unwrap();
    }
    let list = t.store.list_outbound(None, 10).unwrap();
    assert_eq!(list.len(), 1);
    assert_eq!(list[0].turns, 1);
    assert_eq!(list[0].first_message, "initial message");
}

#[cfg(unix)]
#[test]
fn engine_cancel_during_approval_clears_modal_and_allows_resume() {
    use crate::engine::{AskRequest, Engine};
    use std::os::unix::fs::PermissionsExt;
    let dir = tempfile::tempdir().unwrap();
    let script = dir.path().join("mock-claude");
    std::fs::write(&script,r#"#!/usr/bin/env python3
import sys,json
def emit(v):print(json.dumps(v),flush=True)
assert '--permission-prompt-tool' in sys.argv and 'stdio' in sys.argv
init=json.loads(input())
emit(dict(type='control_response',response=dict(subtype='success',request_id=init['request_id'])))
assert json.loads(input())['type']=='user'
emit(dict(type='control_request',request_id='test',request=dict(subtype='can_use_tool',tool_name='Bash',input=dict(command='git status'))))
reply=json.loads(input())['response']['response']
assert reply['behavior']=='allow'
emit(dict(type='result',session_id='thread',result='done'))
"#).unwrap();
    std::fs::set_permissions(&script, std::fs::Permissions::from_mode(0o700)).unwrap();
    let mut cfg = Config {
        name: "local".into(),
        codex_bin: "/missing/codex".into(),
        desktop_notify: false,
        claude_bin: script.display().to_string(),
        default_backend: "claude".into(),
        allowed_dirs: vec![dir.path().display().to_string()],
        ..Default::default()
    };
    cfg.enable_local().unwrap();
    let engine = Engine::new(
        Arc::new(RwLock::new(cfg)),
        Arc::new(Store::open(Path::new(":memory:")).unwrap()),
    );
    engine.approvals.attach(egui::Context::default());
    for (idx, cancel) in [false, true, false].into_iter().enumerate() {
        let task = engine
            .submit(
                "local",
                AskRequest {
                    message: "query".into(),
                    thread_id: (idx > 0).then(|| "thread".into()),
                    ..Default::default()
                },
            )
            .map_err(|e| e.1)
            .unwrap();
        let until = Instant::now() + Duration::from_secs(4);
        let find = || engine.task_for_peer("local", &task.id).map_err(|e| e.1).unwrap();
        while engine.approvals.front().is_none() {
            assert!(Instant::now() < until && !find().is_finished(), "{:?}", find());
            std::thread::sleep(Duration::from_millis(10));
        }
        let prompt = engine.approvals.front().unwrap().0;
        assert_eq!(prompt.task.id, task.id);
        assert_eq!(find().status, "waiting_approval");
        assert!(engine.task_for_peer("other", &task.id).is_err());
        if cancel {
            engine.cancel(&task.id);
        } else {
            engine.approvals.decide(prompt.id, Decision::Once);
        }
        while !find().is_finished() {
            assert!(Instant::now() < until);
            std::thread::sleep(Duration::from_millis(10));
        }
        assert_eq!(find().status, if cancel { "cancelled" } else { "done" });
        assert!(engine.approvals.front().is_none());
    }
    engine.shutdown();
}

#[test]
fn deletion_is_denied_before_queue_or_reuse() {
    for write in [false, true] {
        let (_d, t) = fixture(write);
        for cmd in [
            "git status&&rm test.txt",
            "ls | xargs -n 1 rm",
            "/bin/bash -lc 'pwd; /usr/bin/rm -rf build'",
            "git -C gs rm file",
            "git clean -fd",
            "git branch -D old",
            "git push origin --delete old",
            "find . -name '*.tmp' -delete",
            "find . -exec rm {} +",
            "find . -exec echo {} + -exec rm {} +",
            "echo ok\nsudo -u test rm file",
            "PowerShell.exe -Command \"Remove-Item file\"",
            "cmd /c DEL file",
            "rmdir old",
            "sudo -n rm file",
            "git tag -d old",
            "unlink a",
            "echo \"$(rm file)\"",
        ] {
            let op = command(cmd, &t.task.cwd, json!({"command":cmd})).unwrap();
            assert!(op.kinds.contains(&Kind::Delete), "{cmd}");
            assert_eq!(t.ask(op, "").poll(), Some(false), "{cmd}");
            assert!(t.hub.front().is_none());
            assert_eq!(status(&t), "running");
        }
        assert!(t
            .store
            .approval_log("one")
            .unwrap()
            .iter()
            .all(|(_, kind, _)| kind == "删除操作"));
    }
}

#[test]
fn combined_approval_is_exact_and_network_switch_still_applies() {
    let (_d, t) = fixture(false);
    let op = |cmd: &str| command(cmd, &t.task.cwd, json!({"command":cmd})).unwrap();
    let cmd = "git status && git log -1";
    let mut first = t.ask(op(cmd), "");
    assert_eq!(first.poll(), None);
    assert_eq!(t.hub.front().unwrap().1, 1);
    decide(&t, Decision::Same);
    assert_eq!(first.poll(), Some(true));
    assert_eq!(t.ask(op(cmd), "").poll(), Some(true));
    assert_eq!(t.ask(op("git status && rm test.txt"), "").poll(), Some(false));
    let mut changed = t.ask(op("git status && git log -2"), "");
    assert_eq!(changed.poll(), None);
    decide(&t, Decision::Once);
    assert_eq!(changed.poll(), Some(true));
    t.cfg.write().unwrap().approvals.network = false;
    assert_eq!(t.ask(op("git status && git ls-remote origin"), "").poll(), Some(false));
}

#[test]
fn codex_rejects_mixed_file_deletion_in_writable_task() {
    let (_d, t) = fixture(true);
    let mut c = CodexApprovals::default();
    let start = json!({"method":"item/started","params":{"turnId":"t","item":{"type":"fileChange","id":"a","changes":[
        {"path":"add.txt","kind":{"type":"add"},"diff":"example"},
        {"path":"old.txt","kind":{"type":"delete"}}
    ]}}});
    let req = json!({"method":"item/fileChange/requestApproval","id":11,"params":{"threadId":"th","turnId":"t","itemId":"a"}});
    c.handle(&start, "th", "t", Some(&t));
    c.handle(&req, "th", "t", Some(&t));
    assert_eq!(c.poll()[0]["result"]["decision"], "decline");
    assert!(t.hub.front().is_none());
    assert_eq!(t.store.approval_log("one").unwrap()[0].1, "删除操作");
}

#[cfg(target_os = "linux")]
#[test]
fn popup_failure_retains_request_and_original_deadline() {
    let (_d, t) = fixture(false);
    let mut a = t.ask(Operation::new(Kind::Read, json!({"path":"a"})), "");
    let mut b = t.ask(Operation::new(Kind::Read, json!({"path":"b"})), "");
    let first = t.hub.front().unwrap().0;
    assert!(t.hub.inline_front().is_none());
    assert!(t.hub.fallback_to_main(first.id));
    let (inline, count) = t.hub.inline_front().unwrap();
    assert!(Arc::ptr_eq(&first, &inline));
    assert_eq!(count, 2);
    assert_eq!(status(&t), "waiting_approval");
    assert_eq!(a.poll(), None);
    t.hub.decide(first.id, Decision::Once);
    assert_eq!(a.poll(), Some(true));
    assert!(!t.hub.fallback_to_main(first.id));
    assert!(t.hub.inline_front().is_none());
    assert_eq!(b.poll(), None);
    decide(&t, Decision::Closed);
    assert_eq!(b.poll(), Some(false));
    assert_eq!(status(&t), "running");
}

#[test]
fn explicit_denial_is_distinct_from_close_and_escape() {
    let (_d, t) = fixture(false);
    for decision in [Decision::Closed, Decision::Escape, Decision::Deny] {
        let mut a = t.ask(Operation::new(Kind::Read, Value::Null), "");
        decide(&t, decision);
        assert_eq!(a.poll(), Some(false));
    }
    let notes = t
        .store
        .approval_log("one")
        .unwrap()
        .into_iter()
        .map(|(_, _, note)| note)
        .collect::<Vec<_>>();
    assert_eq!(notes, ["关闭审批窗口，已拒绝", "按 Esc 拒绝", "手动拒绝"]);
}

#[test]
fn second_window_does_not_interrupt_active_approvals() {
    let (_d, t) = fixture(false);
    t.cfg.write().unwrap().codex_bin = "/missing/codex".into();
    let engine = crate::engine::Engine::new(t.cfg.clone(), t.store.clone());
    engine.on_listening();
    assert_eq!(status(&t), "error");
    // 服务启动后接收一条新任务，已标记中断的旧任务保持终态。
    let task = Task { id: "two".into(), ..(*t.task).clone() };
    t.store.create_task(&task).unwrap();
    let t = Turn::new(t.hub.clone(), t.store.clone(), t.cfg.clone(), &task, t.identity.clone());
    let mut ticket = t.ask(Operation::new(Kind::Read, Value::Null), "");
    let second = crate::engine::Engine::new(t.cfg.clone(), t.store.clone());
    engine.on_listening();
    assert_eq!(status(&t), "waiting_approval");
    decide(&t, Decision::Once);
    assert_eq!(ticket.poll(), Some(true));
    assert_eq!(status(&t), "running");
    engine.shutdown();
    second.shutdown();
}
