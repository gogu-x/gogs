use super::*;
use serde_json::json;
use std::collections::HashMap;

// Codex 的反向请求与本机发出的 RPC 可使用相同 ID，必须按方向分开处理。
pub fn reject(msg: &Value) -> Value {
    let id = &msg["id"];
    match msg["method"].as_str().unwrap_or_default() {
        "item/permissions/requestApproval" => json!({"id":id,"result":{"permissions":{},"scope":"turn"}}),
        "item/commandExecution/requestApproval" | "item/fileChange/requestApproval" => {
            json!({"id":id,"result":{"decision":"decline"}})
        }
        "mcpServer/elicitation/request" => json!({"id":id,"result":{"action":"decline","content":null}}),
        _ => json!({"id":id,"error":{"code":-32601,"message":"Unsupported server request"}}),
    }
}

#[derive(Default)]
pub struct CodexApprovals {
    items: HashMap<String, Value>,
    pending: Vec<(Value, Ticket)>,
}
impl CodexApprovals {
    // 每个回合维护自己的等待项。轮询答复时仍能接收取消、撤回以及并行的审批请求。
    pub fn poll(&mut self) -> Vec<Value> {
        let mut replies = Vec::new();
        self.pending.retain_mut(|(msg, ticket)| {
            let Some(ok) = ticket.poll() else { return true };
            let id = &msg["id"];
            replies.push(if !ok {
                reject(msg)
            } else if ticket.op.turn_scope {
                json!({"id":id,"result":{"permissions":msg["params"]["permissions"],"scope":"turn"}})
            } else {
                json!({"id":id,"result":{"decision":"accept"}})
            });
            false
        });
        replies
    }
    pub fn handle(&mut self, msg: &Value, tid: &str, turn_id: &str, turn: Option<&Arc<Turn>>) -> Option<Value> {
        let p = &msg["params"];
        let method = msg["method"].as_str()?;
        if msg.get("id").is_none() {
            if method == "serverRequest/resolved" {
                self.pending.retain(|(m, _)| m["id"] != p["requestId"]);
            } else if p["turnId"] == turn_id {
                let item = &p["item"];
                if let Some(id) = item["id"].as_str() {
                    if method == "item/started" && (item["type"] == "fileChange" || item["type"] == "commandExecution")
                    {
                        self.items.insert(id.into(), item.clone());
                    } else if method == "item/completed" {
                        self.items.remove(id);
                    }
                }
            }
            return None;
        }
        let Some(turn) = turn else { return Some(reject(msg)) };
        if turn_id.is_empty()
            || p["threadId"] != tid
            || p["turnId"] != turn_id
            || !msg["id"].is_string() && !msg["id"].is_number()
        {
            return Some(reject(msg));
        }
        let item = p["itemId"]
            .as_str()
            .and_then(|id| self.items.get(id))
            .unwrap_or(&Value::Null);
        let Some(op) = operation(turn, method, p, item) else {
            turn.audit("Codex 工具", "操作不支持或超出权限");
            return Some(reject(msg));
        };
        self.pending
            .push((msg.clone(), turn.ask(op, p["reason"].as_str().unwrap_or_default())));
        None
    }
}
fn operation(turn: &Turn, method: &str, p: &Value, item: &Value) -> Option<Operation> {
    if !p["additionalPermissions"].is_null()
        || p["availableDecisions"]
            .as_array()
            .is_some_and(|a| !a.iter().any(|d| d == "accept"))
    {
        return None;
    }
    match method {
        "item/commandExecution/requestApproval" => {
            if !p["kind"].is_null() && p["kind"] != "command" {
                return None;
            }
            let cmd = p["command"].as_str().or_else(|| item["command"].as_str());
            let net = &p["networkApprovalContext"];
            if !net.is_null() {
                net["host"].as_str().filter(|s| !s.is_empty())?;
                let mut op = Operation::new(Kind::Network, net.clone());
                if let Some(cmd) = cmd {
                    shell::inspect(&mut op, cmd, &turn.task.cwd);
                    op.detail = json!({"network":net,"command":cmd});
                }
                return Some(op);
            }
            let cmd = cmd?;
            let cwd = p["cwd"]
                .as_str()
                .or_else(|| item["cwd"].as_str())
                .unwrap_or(&turn.task.cwd);
            command(
                cmd,
                cwd,
                json!({"command":cmd,"cwd":cwd,"environment":p["environmentId"]}),
            )
        }
        "item/fileChange/requestApproval" => {
            if !p["grantRoot"].is_null() {
                return None;
            }
            let changes = item["changes"].as_array().filter(|a| !a.is_empty())?;
            let mut op = Operation::new(Kind::Write, json!({"changes":changes}));
            if changes
                .iter()
                .any(|c| c["kind"]["type"] == "delete" || c["kind"] == "delete")
            {
                return Some(Operation::new(Kind::Delete, op.detail));
            }
            for c in changes {
                op.paths.push(c["path"].as_str()?.to_string());
                for name in ["move_path", "movePath"] {
                    if let Some(path) = c["kind"][name].as_str() {
                        op.paths.push(path.into())
                    }
                }
            }
            Some(op)
        }
        "item/permissions/requestApproval" => permissions(&p["permissions"]),
        _ => None,
    }
}

// 只接受可逐个核验的工作区路径。通配符、特殊路径和未知权限不传回。
fn permissions(profile: &Value) -> Option<Operation> {
    let mut op = Operation {
        kinds: vec![],
        detail: profile.clone(),
        paths: vec![],
        command_preview: None,
        turn_scope: true,
    };
    for (key, value) in profile.as_object()? {
        if value.is_null() {
            continue;
        }
        match key.as_str() {
            "network" if value == &json!({"enabled":true}) => op.kinds.push(Kind::Network),
            "fileSystem" => {
                for (field, list) in value.as_object()? {
                    if list.is_null() {
                        continue;
                    }
                    for entry in list.as_array()? {
                        let (access, path) = match field.as_str() {
                            "read" | "write" => (field.as_str(), entry.as_str()?),
                            "entries" if entry["path"]["type"] == "path" => {
                                (entry["access"].as_str()?, entry["path"]["path"].as_str()?)
                            }
                            _ => return None,
                        };
                        let kind = match access {
                            "read" => Kind::Read,
                            "write" => Kind::Write,
                            _ => return None,
                        };
                        if !op.kinds.contains(&kind) {
                            op.kinds.push(kind)
                        }
                        if !Path::new(path).is_absolute() {
                            return None;
                        }
                        op.paths.push(path.to_string());
                    }
                }
            }
            _ => return None,
        }
    }
    (!op.kinds.is_empty()).then_some(op)
}
