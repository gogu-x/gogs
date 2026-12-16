//! 同一次请求内的本机执行记录。对外只能使用 public() 生成的进度，不能序列化整份记录。
use crate::{
    executor::TurnResult,
    store::{now, Task},
};
use anyhow::{ensure, Context, Result};
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};

// 兼容旧版保存在 stage 中的字符串。它只用于展示，不决定执行顺序。
fn progress(text: &str) -> String {
    let title = text.trim();
    if title.is_empty() || title.chars().count() > 32 || title.chars().any(char::is_control) {
        return "执行中".into();
    }
    title.to_owned()
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Question {
    pub id: String,
    pub text: String,
    pub options: Vec<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Event {
    pub at: f64,
    pub stage: String,
    pub note: String,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct Flow {
    #[serde(default)]
    pub brief: String,
    pub stage: String,
    pub revision: u64,
    pub identity: String,
    pub question: Option<Question>,
    pub answers: Vec<(String, String)>,
    pub history: Vec<Event>,
    pub turns: u32,
    pub updated: f64,
    #[serde(default)]
    pub plan: String,
}

#[derive(Deserialize, Default)]
#[serde(default)]
struct Outcome {
    action: String,
    passed: Option<bool>,
    evidence: String,
    question: String,
    options: Vec<String>,
    report: String,
    progress: String,
    plan: String,
}

fn payload(text: &str) -> Option<&str> {
    // 流式后端可能先给出说明，协议只接受最后一个独立标记后的 JSON。
    let text = text.trim().trim_end_matches("```").trim();
    let offset = text
        .rmatch_indices("PEER_WORK ")
        .find(|(i, _)| *i == 0 || text[..*i].ends_with('\n'))?
        .0;
    Some(text[offset + "PEER_WORK ".len()..].trim())
}
impl Flow {
    pub fn start(text: &str, identity: &str) -> Result<Option<Self>> {
        let Some(message) = payload(text) else { return Ok(None) };
        // 异常控制消息也可能含本机记录，不能当作普通回复转发。
        let v: Value = serde_json::from_str(message).context("执行端技能消息格式无效")?;
        ensure!(v["action"] == "start", "执行端技能首轮消息无效");
        let mut flow = Self::new(identity.into());
        flow.brief = v["brief"].as_str().unwrap_or_default().chars().take(8000).collect();
        flow.stage = progress(v["progress"].as_str().unwrap_or_default());
        flow.plan = v["plan"].as_str().unwrap_or_default().chars().take(8000).collect();
        flow.log("执行方已接手");
        Ok(Some(flow))
    }
    pub fn new(identity: String) -> Self {
        Self {
            identity,
            updated: now(),
            ..Default::default()
        }
    }
    pub fn log(&mut self, note: impl Into<String>) {
        self.updated = now();
        self.history.push(Event {
            at: self.updated,
            stage: self.stage.clone(),
            note: note.into(),
        });
    }
    pub fn public(&self, t: &Task) -> Value {
        let stage = match t.status.as_str() {
            "waiting_confirmation" => "等待发起人确认",
            "waiting_approval" => "等待执行方本机审批",
            "blocked" => "等待执行方处理",
            "cancelled" => "已停止",
            "done" => "已交付",
            "error" => "执行中断",
            _ => self.stage.as_str(),
        };
        json!({"task_id":t.id,"status":t.status,"progress":stage,"stage":self.stage,"revision":self.revision,
            "updated_at":self.updated.floor() as u64,"question":self.question,
            "reply":if t.status=="done" {t.reply.as_deref()}else{None}})
    }
    pub fn ask(&mut self, text: String, options: Vec<String>) -> Result<()> {
        ensure!(
            !text.trim().is_empty()
                && text.len() <= 4000
                && options.len() <= 8
                && options.iter().all(|s| !s.trim().is_empty() && s.len() <= 600),
            "业务问题或选项无效"
        );
        self.log(format!("等待业务确认 · {text}"));
        self.question = Some(Question {
            id: uuid::Uuid::new_v4().to_string(),
            text,
            options,
        });
        Ok(())
    }
    pub fn answer(&mut self, id: &str, answer: &str) -> Result<()> {
        let q = self
            .question
            .as_ref()
            .filter(|q| q.id == id)
            .context("问题已处理或已过期")?;
        ensure!(!answer.trim().is_empty() && answer.len() <= 4000, "答复为空或过长");
        ensure!(
            q.options.is_empty() || q.options.iter().any(|s| s == answer),
            "请选择本次问题提供的选项"
        );
        self.answers.push((q.text.clone(), answer.into()));
        self.question = None;
        self.log(format!("发起人已确认 · {answer}"));
        Ok(())
    }
    pub fn advance(&mut self, result: &TurnResult) -> Result<(&'static str, Option<String>)> {
        let out: Outcome =
            serde_json::from_str(payload(&result.reply).context("后端未返回阶段结果")?).context("无法解析阶段结果")?;
        if out.action == "question" {
            self.ask(out.question, out.options)?;
            return Ok(("waiting_confirmation", None));
        }
        ensure!(
            !out.evidence.trim().is_empty() && out.evidence.len() <= 30000,
            "缺少有效阶段依据"
        );
        // 消息只控制任务生命周期。plan 是执行方 AI 自己的上下文，程序不解析或执行它。
        match out.action.as_str() {
            "continue" => {
                ensure!(
                    !out.plan.trim().is_empty() && out.plan.chars().count() <= 8000,
                    "缺少有效的续办说明"
                );
                self.log(out.evidence);
                self.plan = out.plan;
                self.stage = progress(&out.progress);
                Ok(("queued", None))
            }
            "blocked" => {
                self.log(out.evidence);
                Ok(("blocked", None))
            }
            "done" => {
                ensure!(
                    out.passed == Some(true) && !out.report.trim().is_empty() && out.report.len() <= 30000,
                    "缺少明确通过结论或交付结果"
                );
                self.log(out.evidence);
                Ok(("done", Some(out.report)))
            }
            _ => anyhow::bail!("未知的执行消息"),
        }
    }
}
