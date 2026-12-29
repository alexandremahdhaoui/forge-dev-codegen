#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

mod common;

use std::sync::{Arc, Mutex};

use players::controller::{
    ControllerError, PlayerController, PlayerControllerPorts, PlayerControllerWithPorts, SlipController,
};
use players::driver::players::{HttpDriver, HttpDriverConfig, HttpDriverParts};
use players::types::echo_slip::EchoSlip;
use players::types::place::Place;
use players::types::slip::Slip;
use serde_json::{json, Value};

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

        let message = answer["message"].as_str().unwrap();

        assert_eq!(status, 400, "{property} {text:?} answered {answer}");
        assert_eq!((&answer["type"], &answer["status"]), (&json!("requestNotValid"), &json!(400)));
        assert!(message.starts_with(&format!("validating {property:?}: the value does not match the pattern ")), "{message}");
        assert!(text.trim().is_empty() || !message.contains(text), "{message}");
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_text_inside_an_object_or_a_list_is_checked_and_named_by_its_place() {
    let url = format!("{}/players/0042", serve(Arc::default()).await);

    for (property, value, refused) in [
        ("remark", Value::Null, None),
        ("remark", json!("no"), None),
        ("remark", json!("yes"), Some("remark")),
        ("remark", json!("on"), Some("remark")),
        ("labels", json!(["a", null, "b"]), None),
        ("labels", json!(["a", null, "B"]), Some("labels[]")),
        ("homes", json!([{ "street": "Rue" }, { "street": "Rue", "kind": "tent" }]), None),
        ("homes", json!([{ "street": "Rue" }, { "street": "rue" }]), Some("homes[].street")),
        ("homes", json!([{ "street": "Rue", "kind": "car" }]), Some("homes[].kind")),
        ("castle", json!({ "street": "R" }), Some("castle.street")),
        ("position", json!({ "x": 3, "y": 5 }), None),
        ("position", json!({ "x": 3, "y": "a" }), Some("position.y")),
    ] {
        let body = player(property, value);
        let (status, answer) = put(&url, &[("cursor", "ab")], &body).await;

        match refused {
            None => assert_eq!((status, &answer), (200, &body)),
            Some(place) => {
                assert_eq!(status, 400, "{body} answered {answer}");
                assert!(
                    answer["message"].as_str().unwrap().starts_with(&format!("validating {place:?}: ")),
                    "{answer}"
                );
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
                assert!(
                    answer["message"].as_str().unwrap().starts_with(&format!("validating {name:?}: the value ")),
                    "{answer}"
                );
            }
        }
    }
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

    let (status, answer) = echo(&serve(Arc::default()).await, &body).await;

    assert_eq!(status, 400, "{answer}");
    assert_eq!(
        answer,
        json!({ "type": "requestNotValid", "status": 400, "message": "validating \"pinned\": the property is required" })
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn a_body_of_another_form_is_refused_by_its_place_and_never_repeats_what_the_client_sent() {
    let url = serve(Arc::default()).await;
    let sent = "hunter2-hunter2";
    let post = || reqwest::Client::new().post(format!("{url}/slips/one"));
    let refusal = |error_type: &str, status: u16, place: &str, fault: &str| {
        let body = json!({ "type": error_type, "status": status, "message": format!("validating {place:?}: {fault}") });

        (status, body)
    };
    let refused = |place: &str, fault: &str| refusal("requestNotValid", 400, place, fault);

    for (body, place, fault) in [
        (json!(sent), "body", "the value is not an object"),
        (json!([sent]), "body", "the value is not an object"),
        (slip(&[("text", json!({ sent: sent }))]), "text", "the value is not a text"),
        (slip(&[("text", Value::Null)]), "text", "the value is not a text"),
        (slip(&[("count", json!(sent))]), "count", "the value is not an integer"),
        (slip(&[("count", json!(1.5))]), "count", "the value is not an integer"),
        (slip(&[("count", json!(u64::MAX))]), "count", "the value is not an integer"),
        (slip(&[("tags", json!(sent))]), "tags", "the value is not a list"),
        (slip(&[("tags", json!([null, 7]))]), "tags[]", "the value is not a text"),
        (slip(&[("place", json!(sent))]), "place", "the value is not an object"),
        (slip(&[("place", json!({}))]), "place.name", "the property is required"),
        (slip(&[("mood", json!(sent))]), "mood", "the value is not one of calm, very-loud"),
    ] {
        assert_eq!(echo(&url, &body).await, refused(place, fault), "{body}");
    }

    for (property, value, place, fault) in [
        ("scores", json!({ sent: sent }), "scores.*", "the value is not a number"),
        ("placesByName", json!({ sent: { "name": 7 } }), "placesByName.*.name", "the value is not a text"),
        ("homes", json!([{ "street": 7 }]), "homes[].street", "the value is not a text"),
    ] {
        let body = player(property, value);

        assert_eq!(put(&format!("{url}/players/0042"), &[("cursor", "ab")], &body).await, refused(place, fault));
    }

    let json = "application/json";

    for (request, error_type, status, fault) in [
        (post().header("content-type", json).body(format!("{{\"text\": {sent}")), "requestNotValid", 400, "the text is no JSON"),
        (post().body(sent), "contentTypeNotJson", 415, "the header content-type is not application/json"),
        (post().header("content-type", json).body(vec![b' '; 2 * 1024 * 1024 + 1]), "bodyTooLarge", 413, "the text cannot be read"),
    ] {
        assert_eq!(answer(request).await, refusal(error_type, status, "body", fault));
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_request_without_an_operation_is_refused_with_a_body() {
    let url = serve(Arc::default()).await;
    let client = reqwest::Client::new();

    assert_eq!(
        answer(client.get(format!("{url}/unknown"))).await,
        (404, json!({ "type": "pathNotFound", "status": 404, "message": "no operation has this path" }))
    );

    let wrong = client.delete(format!("{url}/slips/one")).send().await.unwrap();

    assert_eq!(wrong.headers()["allow"], "POST");
    assert_eq!(
        (wrong.status().as_u16(), wrong.json::<Value>().await.unwrap()),
        (405, json!({ "type": "methodNotAllowed", "status": 405, "message": "no operation of this path has this method" }))
    );
}

#[tokio::test(flavor = "multi_thread")]
async fn a_value_that_may_be_null_is_checked_as_the_client_sent_it() {
    let url = serve(Arc::default()).await;

    for (property, value) in [("pinned", "x"), ("mood", "wild"), ("mood", " calm "), ("remark", "x")] {
        let (status, answer) = echo(&url, &slip(&[(property, json!(value))])).await;

        assert_eq!(status, 400, "{property} {value:?} answered {answer}");
        assert!(answer["message"].as_str().unwrap().contains(property), "{answer}");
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
