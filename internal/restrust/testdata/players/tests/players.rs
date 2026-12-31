#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

mod common;
mod errors;

use std::sync::{Arc, Mutex};

use players::controller::{
    ControllerError, PlayerController, PlayerControllerPorts, PlayerControllerWithPorts, SlipController,
};
use players::driver::players::{HttpDriver, HttpDriverConfig, HttpDriverParts};
use players::types::echo_slip::EchoSlip;
use players::types::place::Place;
use players::types::slip::Slip;
use serde_json::{json, Value};

use errors::wrong;

#[derive(Default)]
struct RecordingController {
    reached: Mutex<Vec<EchoSlip>>,
}

impl SlipController for RecordingController {
    fn echo(&self, input: EchoSlip) -> Result<Slip, ControllerError> {
        self.reached.lock().unwrap().push(input.clone());

        Ok(Slip {
            text: input.text,
            pinned: input.pinned,
            mood: input.mood,
            count: input.count,
            tags: input.tags,
            place: input.place,
            remark: input.remark,
            nickname: input.nickname,
        })
    }

    fn find_place(&self, input: Place) -> Result<Place, ControllerError> {
        Ok(input)
    }
}

async fn serve(slips: Arc<RecordingController>) -> String {
    let players: Arc<dyn PlayerController> = Arc::new(PlayerControllerWithPorts::new(PlayerControllerPorts {}));
    let config = HttpDriverConfig {
        addr: "127.0.0.1:0".to_string(),
        open_requests: 256,
        request_time_limit: std::time::Duration::from_secs(30),
    };
    let mut driver = HttpDriver::new(HttpDriverParts {
        config,
        random_number: common::random_number,
        now: common::now,
        player_controller: players,
        slip_controller: slips,
        observability_controller: Arc::new(common::NothingRecorded),
    });
    driver.bind().await.unwrap();

    let url = format!("http://127.0.0.1:{}", driver.local_port().unwrap());

    tokio::spawn(async move { driver.serve().await.unwrap() });

    url
}

async fn answer(request: reqwest::RequestBuilder) -> (u16, Value) {
    let response = request.send().await.unwrap();
    let status = response.status().as_u16();
    let text = response.text().await.unwrap();

    (status, serde_json::from_str(&text).unwrap_or(Value::String(text)))
}

async fn put(url: &str, query: &[(&str, &str)], body: &Value) -> (u16, Value) {
    answer(reqwest::Client::new().put(url).query(query).json(body)).await
}

fn player(property: &str, value: Value) -> Value {
    let mut body = json!({ "alias": "Linus", "homes": [] });
    body[property] = value;

    body
}

#[tokio::test(flavor = "multi_thread")]
async fn a_text_reaches_the_controller_only_when_its_pattern_matches() {
    let url = format!("{}/players/0042", serve(Arc::default()).await);

    for (property, text, admitted) in [
        ("alias", "Dreamer", true),
        ("alias", "Linus7", false),
        ("alias", "", false),
        ("alias", " Linus ", false),
        ("alias", "Linus\n", false),
        ("alias", "Rêveur", false),
        ("part", "a b-d c", true),
        ("part", "b\nd", false),
        ("part", "b\u{2028}d", false),
        ("word", "a_9", true),
        ("word", "é", false),
        ("blank", "\u{feff}", true),
        ("blank", "\u{a0}", true),
        ("blank", "\u{85}", false),
        ("solid", "\u{85}", true),
        ("solid", "a\u{3000}", false),
        ("punctuation", "[-]", true),
        ("punctuation", "&~\"", true),
        ("punctuation", "(!)", false),
        ("letters", "Rêveur", true),
        ("letters", "R2", false),
    ] {
        let body = player(property, json!(text));
        let (status, answer) = put(&url, &[("cursor", "ab")], &body).await;

        if admitted {
            assert_eq!((status, &answer), (200, &body), "{property} {text:?}");

            continue;
        }

        let detail = detail_at(&answer, &format!("#/{property}"));

        assert_eq!(status, 400, "{property} {text:?} answered {answer}");
        assert!(detail.starts_with(&format!("The value {property} must match the pattern ")), "{detail}");
        assert!(text.trim().is_empty() || !detail.contains(text), "{detail}");
    }
}

fn detail_at(answer: &Value, pointer: &str) -> String {
    let errors = answer["errors"].as_array().unwrap();

    assert_eq!((errors.len(), &errors[0]["pointer"]), (1, &json!(pointer)), "{answer}");

    errors[0]["detail"].as_str().unwrap().to_string()
}

#[tokio::test(flavor = "multi_thread")]
async fn a_text_inside_an_object_or_a_list_is_checked_and_named_by_its_place() {
    let url = format!("{}/players/0042", serve(Arc::default()).await);

    for (property, value, refused) in [
        ("remark", Value::Null, None),
        ("remark", json!("no"), None),
        ("remark", json!("yes"), Some("#/remark")),
        ("remark", json!("on"), Some("#/remark")),
        ("labels", json!(["a", null, "b"]), None),
        ("labels", json!(["a", null, "B"]), Some("#/labels/2")),
        ("homes", json!([{ "street": "Rue" }, { "street": "Rue", "kind": "tent" }]), None),
        ("homes", json!([{ "street": "Rue" }, { "street": "rue" }]), Some("#/homes/1/street")),
        ("homes", json!([{ "street": "Rue", "kind": "car" }]), Some("#/homes/0/kind")),
        ("castle", json!({ "street": "R" }), Some("#/castle/street")),
        ("position", json!({ "x": 3, "y": 5 }), None),
        ("position", json!({ "x": 3, "y": "a" }), Some("#/position/y")),
    ] {
        let body = player(property, value);
        let (status, answer) = put(&url, &[("cursor", "ab")], &body).await;

        match refused {
            None => assert_eq!((status, &answer), (200, &body)),
            Some(pointer) => {
                assert_eq!(status, 400, "{body} answered {answer}");
                assert!(detail_at(&answer, pointer).starts_with(&format!("The value {} must ", &pointer[2..])), "{answer}");
            }
        }
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_path_value_and_a_query_value_are_checked_like_a_property() {
    let url = serve(Arc::default()).await;
    let body = player("alias", json!("Linus"));

    for (tag, lang, cursor, refused) in [
        ("0042", None, "ab", None),
        ("0042", Some("fr"), "éé", None),
        ("0042", None, "éééé", None),
        ("42", None, "ab", Some("tag")),
        ("0042%0A", None, "ab", Some("tag")),
        ("%D9%A1%D9%A1%D9%A1%D9%A1", None, "ab", Some("tag")),
        ("0042", Some("de"), "ab", Some("lang")),
        ("0042", Some(" fr "), "ab", Some("lang")),
        ("0042", None, "a", Some("cursor")),
        ("0042", None, "", Some("cursor")),
        ("0042", None, "abcde", Some("cursor")),
        ("0042", None, "a1", Some("cursor")),
    ] {
        let mut query = vec![("cursor", cursor)];
        query.extend(lang.map(|lang| ("lang", lang)));

        let (status, answer) = put(&format!("{url}/players/{tag}"), &query, &body).await;

        match refused {
            None => assert_eq!(status, 200, "{answer}"),
            Some(name) => {
                assert_eq!(status, 400, "{tag} {query:?} answered {answer}");
                assert_eq!(answer["errors"][0]["parameter"], name, "{answer}");
                assert!(answer["errors"][0].get("pointer").is_none(), "{answer}");
            }
        }
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn one_answer_lists_every_wrong_value_of_a_request() {
    let url = serve(Arc::default()).await;
    let body = json!({ "homes": [{ "street": "rue" }, { "kind": "car", "street": "Rue" }], "scores": { "a/b ü~": "x", "c": 1 }, "steps": 0 });

    let answer = put(&format!("{url}/players/42"), &[("lang", "de"), ("page", "many")], &body).await;
    let (_, listed) = &answer;
    let places: Vec<&Value> = listed["errors"]
        .as_array()
        .unwrap()
        .iter()
        .map(|mistake| mistake.get("parameter").or(mistake.get("pointer")).unwrap())
        .collect();

    assert_eq!(answer.0, 400, "{listed}");
    assert_eq!(listed["detail"], format!("{} values of the request are wrong.", places.len()));

    for wanted in ["tag", "cursor", "lang", "page", "#/alias", "#/homes/0/street", "#/homes/1/kind", "#/scores/a~1b%20%C3%BC~0", "#/steps"] {
        assert!(places.contains(&&json!(wanted)), "{wanted} is missing in {listed}");
    }

    assert_eq!(places.len(), 9, "{listed}");
}

#[tokio::test(flavor = "multi_thread")]
async fn a_long_list_of_mistakes_is_cut_and_the_answer_says_so() {
    let url = serve(Arc::default()).await;
    let labels = vec!["B"; 250];

    let (_, answer) = put(&format!("{url}/players/0042"), &[("cursor", "ab")], &player("labels", json!(labels))).await;

    assert_eq!(answer["detail"], "250 values of the request are wrong. The list errors holds the first 100.");
    assert_eq!(answer["errors"].as_array().unwrap().len(), 100);
    assert_eq!(answer["errors"][99]["pointer"], "#/labels/99");
}

#[tokio::test(flavor = "multi_thread")]
async fn a_long_name_that_a_client_sends_stands_in_the_answer_only_with_its_start_and_a_mark() {
    let url = format!("{}/players/0042", serve(Arc::default()).await);

    for (name, shown) in [("ü".repeat(64), "%C3%BC".repeat(64)), ("a".repeat(65), "a".repeat(64) + "..."), ("a".repeat(1_900_000), "a".repeat(64) + "...")] {
        let (_, answer) = put(&url, &[("cursor", "ab")], &player("scores", json!({ name: "x" }))).await;

        assert_eq!(answer["errors"][0]["pointer"], format!("#/scores/{shown}"));
        assert_eq!(answer["errors"][0]["detail"], format!("The value scores/{shown} must be a number."));
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_list_of_mistakes_ends_before_it_is_longer_than_its_limit() {
    let url = format!("{}/players/0042", serve(Arc::default()).await);
    let (status, answer) = put(&url, &[("cursor", "ab")], &player("badges", json!({ "🎉".repeat(64): vec!["x"; 90] }))).await;

    let listed = answer["errors"].as_array().unwrap();
    let length = answer["errors"].to_string().len() - listed.len() - 1;

    assert_eq!(status, 400);
    assert!(length <= 16_384 && length > 16_384 * 9 / 10, "the list has {length} bytes");
    assert_eq!(
        answer["detail"],
        format!("90 values of the request are wrong. The list errors holds the first {}.", listed.len())
    );
}

fn slip(changes: &[(&str, Value)]) -> Value {
    let mut body = json!({ "text": "a", "pinned": null, "mood": null, "count": null, "tags": [null, "x"], "place": null });
    for (property, value) in changes {
        body[*property] = value.clone();
    }

    body
}

async fn echo(url: &str, body: &Value) -> (u16, Value) {
    answer(reqwest::Client::new().post(format!("{url}/slips/one")).json(body)).await
}

#[tokio::test(flavor = "multi_thread")]
async fn null_absent_and_a_value_come_back_as_they_were_sent() {
    let url = serve(Arc::default()).await;

    for body in [
        slip(&[]),
        slip(&[("remark", Value::Null)]),
        slip(&[("remark", json!("kept"))]),
        slip(&[("pinned", json!("high")), ("mood", json!("very-loud")), ("count", json!(3)), ("place", json!({ "name": "home" }))]),
    ] {
        assert_eq!(echo(&url, &body).await, (200, body));
    }

    for (property, value) in [
        ("placesByName", json!({ "a": { "name": "home" } })),
        ("scores", json!({ "a": 1.5 })),
    ] {
        let body = player(property, value);

        assert_eq!(put(&format!("{url}/players/0042"), &[("cursor", "ab")], &body).await, (200, body));
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_required_property_that_may_be_null_is_refused_by_name_when_it_is_missing() {
    let mut body = slip(&[]);
    body.as_object_mut().unwrap().remove("pinned");

    assert_eq!(echo(&serve(Arc::default()).await, &body).await, wrong(&[("#/pinned", "is required")]));
}

#[tokio::test(flavor = "multi_thread")]
async fn a_body_of_another_form_is_refused_by_its_place_and_never_repeats_a_value_that_the_client_sent() {
    let url = serve(Arc::default()).await;
    let sent = "hunter2-hunter2";
    let post = || reqwest::Client::new().post(format!("{url}/slips/one"));

    for (body, place, must) in [
        (json!(sent), "#", "must be an object"),
        (json!([sent]), "#", "must be an object"),
        (slip(&[("text", json!({ sent: sent }))]), "#/text", "must be a text"),
        (slip(&[("text", Value::Null)]), "#/text", "must be a text"),
        (slip(&[("count", json!(sent))]), "#/count", "must be an integer"),
        (slip(&[("count", json!(1.5))]), "#/count", "must be an integer"),
        (slip(&[("count", json!(u64::MAX))]), "#/count", "must be an integer"),
        (slip(&[("tags", json!(sent))]), "#/tags", "must be a list"),
        (slip(&[("tags", json!([null, 7]))]), "#/tags/1", "must be a text"),
        (slip(&[("place", json!(sent))]), "#/place", "must be an object"),
        (slip(&[("place", json!({}))]), "#/place/name", "is required"),
        (slip(&[("mood", json!(sent))]), "#/mood", "must be one of calm, very-loud"),
    ] {
        assert_eq!(echo(&url, &body).await, wrong(&[(place, must)]), "{body}");
    }

    for (property, value, place, must) in [
        ("scores", json!({ "a": sent }), "#/scores/a", "must be a number"),
        ("placesByName", json!({ "a": { "name": 7 } }), "#/placesByName/a/name", "must be a text"),
        ("homes", json!([{ "street": 7 }]), "#/homes/0/street", "must be a text"),
    ] {
        let body = player(property, value);

        assert_eq!(put(&format!("{url}/players/0042"), &[("cursor", "ab")], &body).await, wrong(&[(place, must)]));
    }

    let json = "application/json";
    let no_json = post().header("content-type", json).body(format!("{{\"text\": {sent}"));

    assert_eq!(answer(no_json).await, wrong(&[("#", "must be valid JSON")]));
    assert_eq!(answer(post().body(sent)).await, standard(415, "Unsupported Media Type"));

    let too_large = post().header("content-type", json).body(vec![b' '; 2 * 1024 * 1024 + 1]);

    assert_eq!(answer(too_large).await, standard(413, "Content Too Large"));
}

fn standard(status: u16, title: &str) -> (u16, Value) {
    (status, json!({ "type": "about:blank", "title": title, "status": status }))
}

#[tokio::test(flavor = "multi_thread")]
async fn a_request_without_an_operation_is_refused_with_a_body() {
    let url = serve(Arc::default()).await;
    let client = reqwest::Client::new();

    assert_eq!(answer(client.get(format!("{url}/unknown"))).await, standard(404, "Not Found"));

    let refused = client.delete(format!("{url}/slips/one")).send().await.unwrap();

    assert_eq!((&refused.headers()["allow"], &refused.headers()["content-type"]), (&"POST".parse().unwrap(), &"application/problem+json".parse().unwrap()));
    assert_eq!((refused.status().as_u16(), refused.json::<Value>().await.unwrap()), standard(405, "Method Not Allowed"));
}

#[tokio::test(flavor = "multi_thread")]
async fn a_value_that_may_be_null_is_checked_as_the_client_sent_it() {
    let url = serve(Arc::default()).await;

    for (property, value) in [("pinned", "x"), ("mood", "wild"), ("mood", " calm "), ("remark", "x")] {
        let (status, answer) = echo(&url, &slip(&[(property, json!(value))])).await;

        assert_eq!(status, 400, "{property} {value:?} answered {answer}");
        detail_at(&answer, &format!("#/{property}"));
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn the_controller_gets_every_text_byte_for_byte_as_the_client_sent_it() {
    let slips = Arc::new(RecordingController::default());
    let url = format!("{}/slips/%20%20hello%20%20?lang=%20%20hello%20%20", serve(slips.clone()).await);

    for sent in ["  hello  ", "\t hello \n", "\u{a0}hello\u{2003}", "    "] {
        let body = slip(&[
            ("text", json!(sent)),
            ("pinned", json!(sent)),
            ("tags", json!([sent])),
            ("place", json!({ "name": sent })),
            ("nickname", json!(sent)),
            ("remark", json!(sent)),
        ]);

        assert_eq!(answer(reqwest::Client::new().post(&url).json(&body)).await, (200, body));

        let input = slips.reached.lock().unwrap().pop().unwrap();

        assert_eq!(input.state, "  hello  ");
        assert_eq!(input.lang.as_deref(), Some("  hello  "));
        assert_eq!(input.remark, Some(Some(sent.to_string())));
        assert_eq!(input.place.unwrap().name, sent);
    }
}
