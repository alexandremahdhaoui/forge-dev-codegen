#![allow(clippy::disallowed_methods)]

use stores::adapter::sample_sqlite::{SampleSqliteStore, SampleSqliteStoreConfig};
use stores::port::sample_store::SampleStore;
use stores::types::sample::Sample;

#[test]
fn the_store_and_the_text_of_go_keep_each_bit_of_every_number() {
    let directory = env!("CARGO_MANIFEST_DIR");
    let numbers = std::fs::read_to_string(format!("{directory}/numbers_of_go.txt")).unwrap();
    let config = SampleSqliteStoreConfig {
        path: ":memory:".to_string(),
        create_missing_tables: false,
    };
    let store = SampleSqliteStore::new(config, &Default::default()).unwrap();
    let mut texts = String::new();
    let mut changed = Vec::new();

    for (index, line) in numbers.lines().enumerate() {
        let (bits, text) = line.split_once(' ').unwrap();
        let value = f64::from_bits(bits.parse().unwrap());
        let sample = Sample {
            id: index.to_string(),
            value,
        };
        store.put(sample.clone()).unwrap();
        texts += &serde_json::to_string(&sample).unwrap();
        texts.push('\n');

        let stored = store.get(&sample.id).unwrap().unwrap().value;
        let of_go = serde_json::from_str::<f64>(text).unwrap();
        if stored.to_bits() != value.to_bits() || of_go.to_bits() != value.to_bits() {
            changed.push(format!("{text}: the store gives {stored}, the text of Go gives {of_go}"));
        }
    }

    std::fs::write(format!("{directory}/numbers_of_rust.txt"), texts).unwrap();
    assert_eq!(numbers.lines().count(), 10_000);
    assert!(changed.is_empty(), "{} numbers changed, such as {}", changed.len(), changed[0]);
}
