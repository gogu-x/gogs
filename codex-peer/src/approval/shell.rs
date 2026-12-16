//! 对发给 Peer 的命令做静态检查。只识别可见的调用，不运行命令、不展开变量或读取脚本。
use super::{Kind, Operation};
use std::path::Path;

pub(super) fn inspect(op: &mut Operation, cmd: &str, cwd: &str) {
    let mut check = Check { op, cwd };
    if check.script(cmd, 0) {
        check.op.kinds.push(Kind::Delete);
    }
}

struct Check<'a> {
    op: &'a mut Operation,
    cwd: &'a str,
}

fn executable(word: &str) -> String {
    let name = word.rsplit(['/', '\\']).next().unwrap_or_default().to_ascii_lowercase();
    name.strip_suffix(".exe").unwrap_or(&name).to_owned()
}

impl Check<'_> {
    // 按实际命令边界检查，保留引号内的普通文本。引号内的命令替换仍可能执行。
    fn script(&mut self, text: &str, depth: usize) -> bool {
        let mut args = Vec::new();
        let mut word = String::new();
        let mut quote = None;
        let mut chars = text.chars().peekable();
        while let Some(c) = chars.next() {
            if quote == Some(c) {
                quote = None;
                continue;
            }
            if quote == Some('\'') {
                word.push(c);
                continue;
            }
            if c == '\\' {
                match chars.peek() {
                    Some('\n') => {
                        chars.next();
                    }
                    Some(' ' | '\'' | '"' | '\\' | ';' | '&' | '|' | '$' | '`') => word.push(chars.next().unwrap()),
                    _ => word.push(c),
                }
                continue;
            }
            if c == '`' || (c == '$' && chars.peek() == Some(&'(')) {
                let end = if c == '$' {
                    chars.next();
                    ')'
                } else {
                    c
                };
                let inner: String = chars.by_ref().take_while(|ch| *ch != end).collect();
                if depth < 12 && self.script(&inner, depth + 1) {
                    return true;
                }
                word.push_str("$()");
                continue;
            }
            if quote.is_some() {
                word.push(c);
            } else if matches!(c, '\'' | '"') {
                quote = Some(c);
            } else if c == '#' && word.is_empty() {
                for next in chars.by_ref() {
                    if next == '\n' {
                        break;
                    }
                }
                if self.invocation(&args, depth) {
                    return true;
                }
                args.clear();
            } else if c.is_whitespace() || matches!(c, ';' | '&' | '|' | '(' | ')') {
                if !word.is_empty() {
                    args.push(std::mem::take(&mut word));
                }
                if matches!(c, ';' | '&' | '|' | '(' | ')' | '\n' | '\r') {
                    if self.invocation(&args, depth) {
                        return true;
                    }
                    args.clear();
                }
            } else {
                word.push(c);
            }
        }
        if !word.is_empty() {
            args.push(word);
        }
        self.invocation(&args, depth)
    }

    fn invocation(&mut self, mut args: &[String], depth: usize) -> bool {
        while let Some((first, rest)) = args.split_first() {
            args = rest;
            if first.split_once('=').is_some_and(|(name, _)| {
                !name.is_empty() && name.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'_')
            }) {
                continue;
            }
            let name = executable(first);
            match name.as_str() {
                "command" if args.first().is_some_and(|v| matches!(v.as_str(), "-v" | "-V")) => return false,
                "rm" | "rmdir" | "unlink"
                    if args
                        .first()
                        .is_some_and(|v| matches!(v.as_str(), "--help" | "--version")) =>
                {
                    return false
                }
                "rm" | "rmdir" | "unlink" | "trash" | "trash-put" | "shred" | "del" | "erase" | "rd"
                | "remove-item" | "ri" | "delete" => return true,
                "sudo" | "env" | "exec" | "command" | "nohup" | "xargs" | "doas" | "busybox" | "time" => {
                    while let Some((flag, more)) = args.split_first().filter(|(v, _)| v.starts_with('-')) {
                        args = more;
                        let takes_value = match name.as_str() {
                            "sudo" | "doas" | "env" => matches!(flag.as_str(), "-u" | "-g" | "--user" | "--group"),
                            "xargs" => matches!(flag.as_str(), "-n" | "-P" | "-I" | "-s" | "-L" | "-d"),
                            _ => false,
                        };
                        if takes_value {
                            args = args.get(1..).unwrap_or_default();
                        }
                    }
                    continue;
                }
                "if" | "then" | "else" | "do" | "while" | "!" | "{" => continue,
                "bash" | "sh" | "dash" | "zsh" | "fish" | "ksh" | "cmd" | "powershell" | "pwsh" => {
                    if depth >= 12 {
                        return false;
                    }
                    let Some(i) = args.iter().position(|s| {
                        (s.starts_with('-') && s.ends_with('c'))
                            || s.eq_ignore_ascii_case("/c")
                            || s.eq_ignore_ascii_case("-command")
                    }) else {
                        return false;
                    };
                    let body = &args[i + 1..];
                    if matches!(name.as_str(), "powershell" | "pwsh" | "cmd") && body.len() > 1 {
                        return self.invocation(body, depth + 1);
                    }
                    return body.first().is_some_and(|s| self.script(s, depth + 1));
                }
                "eval" if depth < 12 => return self.script(&args.join(" "), depth + 1),
                "git" => return self.git(args),
                "docker" | "podman" => {
                    return args.first().is_some_and(|s| matches!(s.as_str(), "rm" | "rmi"))
                        || args.windows(2).any(|p| {
                            matches!(p[0].as_str(), "image" | "container" | "volume" | "network" | "system")
                                && matches!(p[1].as_str(), "rm" | "prune")
                        })
                }
                "kubectl" => return args.iter().any(|s| s == "delete"),
                "find" => {
                    if args.iter().any(|s| s == "-delete") {
                        return true;
                    }
                    // 每个 -exec 只检查自己的参数，避免嵌套 find 重复扫描后续命令。
                    return depth < 12
                        && args
                            .split(|s| matches!(s.as_str(), "-exec" | "-execdir" | "-ok" | "-okdir"))
                            .skip(1)
                            .any(|cmd| self.invocation(cmd, depth + 1));
                }
                "rsync" => {
                    return args
                        .iter()
                        .any(|s| s == "--delete" || s.starts_with("--delete-") || s == "--remove-source-files")
                }
                "curl" | "wget" | "invoke-restmethod" | "invoke-webrequest" => {
                    self.network();
                    return args.iter().any(|s| {
                        matches!(
                            s.to_ascii_lowercase().as_str(),
                            "-xdelete" | "--request=delete" | "--method=delete"
                        )
                    }) || args.windows(2).any(|p| {
                        matches!(p[0].as_str(), "-X" | "--request" | "--method" | "-Method")
                            && p[1].eq_ignore_ascii_case("delete")
                    });
                }
                "cd" | "pushd" => {
                    if let Some(path) = args.iter().find(|s| !s.starts_with('-')) {
                        self.op
                            .paths
                            .push(Path::new(self.cwd).join(path).to_string_lossy().into_owned());
                    }
                }
                _ => {}
            }
            break;
        }
        false
    }

    fn network(&mut self) {
        if !self.op.kinds.contains(&Kind::Network) {
            self.op.kinds.push(Kind::Network);
        }
    }

    fn git(&mut self, mut args: &[String]) -> bool {
        let mut dir = Path::new(self.cwd).to_owned();
        while let Some((opt, rest)) = args.split_first().filter(|(s, _)| s.starts_with('-')) {
            args = rest;
            if opt == "-C" || opt == "-c" {
                let Some((value, rest)) = args.split_first() else {
                    return false;
                };
                args = rest;
                if opt == "-C" {
                    dir.push(value);
                    self.op.paths.push(dir.to_string_lossy().into_owned());
                }
            }
        }
        let Some((sub, args)) = args.split_first() else {
            return false;
        };
        if matches!(sub.as_str(), "fetch" | "push" | "pull" | "clone" | "ls-remote") {
            self.network();
        }
        let flags = args.iter().take_while(|v| *v != "--");
        if matches!(sub.as_str(), "rm" | "clean" | "push")
            && flags
                .clone()
                .any(|s| s == "--dry-run" || (s.starts_with('-') && !s.starts_with("--") && s.contains('n')))
        {
            return false;
        }
        match sub.as_str() {
            "rm" | "clean" => true,
            "branch" | "tag" | "push" | "update-ref" => {
                flags
                    .clone()
                    .any(|s| s == "--delete" || (s.starts_with('-') && !s.starts_with("--") && s.contains(['d', 'D'])))
                    || (sub == "push" && args.iter().any(|s| s.starts_with(':')))
            }
            "stash" => args.first().is_some_and(|s| matches!(s.as_str(), "drop" | "clear")),
            "remote" | "worktree" => args.first().is_some_and(|s| matches!(s.as_str(), "remove" | "rm")),
            _ => false,
        }
    }
}
