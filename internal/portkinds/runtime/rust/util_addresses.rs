{{ .Header }}

pub fn has_a_user_or_a_password(address: &str) -> bool {
    match address.split_once("://") {
        None => !is_a_path(address) && has_a_password(address),
        Some(("file", _)) => false,
        Some(("ssh" | "git+ssh" | "ssh+git", rest)) => has_a_password(rest),
        Some((_, rest)) => rest.contains(['@', '?', '#']),
    }
}

pub fn without_a_secret_path(address: &str) -> &str {
    match address.split_once("://") {
        None | Some(("file" | "ssh" | "git+ssh" | "ssh+git", _)) => address,
        Some((_, rest)) => address.strip_suffix(rest.trim_start_matches(|letter| letter != '/')).unwrap_or(address),
    }
}

fn has_a_password(rest: &str) -> bool {
    let host = rest.split('/').next().unwrap_or_default();
    let users = [rest.split_once('@'), host.rsplit_once('@')];
    users.into_iter().flatten().any(|(user, _)| user.contains(':'))
}

fn is_a_path(address: &str) -> bool {
    address.split(':').next().is_some_and(|start| start.contains('/'))
}
