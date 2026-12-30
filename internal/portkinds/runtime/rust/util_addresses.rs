{{ .Header }}

pub fn has_a_user_or_a_password(address: &str) -> bool {
    let has_a_password = |rest: &str| rest.rsplit_once('@').is_some_and(|(user, _)| user.contains(':'));
    match address.split_once("://") {
        None => !is_a_path(address) && has_a_password(address),
        Some(("file", _)) => false,
        Some(("ssh" | "git+ssh" | "ssh+git", rest)) => has_a_password(rest),
        Some((_, rest)) => rest.contains(['@', '?']),
    }
}

fn is_a_path(address: &str) -> bool {
    address.split(':').next().is_some_and(|start| start.contains('/'))
}
