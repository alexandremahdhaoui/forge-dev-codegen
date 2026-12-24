pub fn are_equal(offered: &str, known: &str) -> bool {
    let difference = offered
        .bytes()
        .zip(known.bytes())
        .fold(0, |seen, (left, right)| seen | (left ^ right));

    offered.len() == known.len() && std::hint::black_box(difference) == 0
}
