
#[cfg(test)]
mod tests {
    use super::*;
    use tokio::io::{AsyncReadExt, AsyncWriteExt};

    const LIMIT: std::time::Duration = std::time::Duration::from_secs(30);

    fn frame(kind: u8, flags: u8, call: u32, length: u8) -> Vec<u8> {
        let mut bytes = vec![0, 0, length, kind, flags];
        bytes.extend(call.to_be_bytes());
        bytes.resize(9 + usize::from(length), 0);

        bytes
    }

    async fn both_ends() -> (tokio::net::TcpStream, tokio::net::TcpStream) {
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let address = listener.local_addr().unwrap();
        let (accepted, client) = tokio::join!(listener.accept(), tokio::net::TcpStream::connect(address));

        (accepted.unwrap().0, client.unwrap())
    }

    async fn connection_with_a_call() -> Connection {
        let now = || (std::time::SystemTime::now(), std::time::Instant::now());
        let mut connection = Connection::new(both_ends().await.0, LIMIT, now);
        connection.has_received(&[0; COUNT_OF_THE_FIRST_BYTES]);
        connection.has_received(&frame(HEADERS, 0, 1, 5));

        connection
    }

    #[tokio::test]
    async fn only_an_open_call_has_an_unread_answer() {
        let mut connection = connection_with_a_call().await;
        connection.has_sent(&frame(HEADERS, 0, 1, 5));
        assert!(connection.unread_answers.contains(&1));

        connection.has_received(&frame(RESET, 0, 1, 4));
        connection.has_sent(&frame(DATA, 0, 1, 5));
        connection.has_sent(&frame(HEADERS, 0, 1, 5));
        connection.has_received(&frame(HEADERS, IS_THE_LAST, 1, 5));
        assert!(connection.unread_answers.is_empty() && connection.open_calls.is_empty());

        connection.has_received(&frame(HEADERS, IS_THE_LAST, 3, 5));
        connection.has_sent(&frame(HEADERS, 0, 3, 5));
        connection.has_sent(&frame(DATA, IS_THE_LAST, 3, 5));
        assert!(connection.unread_answers.is_empty() && connection.open_calls.is_empty());
    }

    #[tokio::test]
    async fn each_part_of_an_answer_shows_that_the_client_reads() {
        let mut connection = connection_with_a_call().await;
        connection.has_sent(&frame(HEADERS, 0, 1, 5));

        let answer = frame(DATA, 0, 1, 200);
        connection.has_sent(&answer[..100]);

        let earlier = connection.now() - LIMIT;
        connection.client_read_at = earlier;
        connection.has_sent(&answer[100..]);
        assert!(connection.client_read_at > earlier);

        connection.client_read_at = earlier;
        connection.has_sent(&frame(PING, IS_AN_ANSWER, 0, 8));
        assert!(connection.client_read_at == earlier);
    }

    #[tokio::test]
    async fn a_client_is_heard_while_its_answer_waits_for_room() {
        let (stream, mut client) = both_ends().await;
        let mut socket = Socket::new(stream);
        let answer = vec![0; 1 << 20];

        let heard = tokio::spawn(async move {
            let mut bytes = [0; 1];

            std::future::poll_fn(|context| {
                while Pin::new(&mut socket).poll_write(context, &answer).is_ready() {}

                Pin::new(&mut socket).poll_read(context, &mut ReadBuf::new(&mut bytes))
            })
            .await
            .unwrap();

            bytes[0]
        });

        tokio::time::sleep(PAUSE_BETWEEN_WRITES * 5 / 2).await;
        client.write_all(&[7]).await.unwrap();

        let heard = tokio::time::timeout(PAUSE_BETWEEN_WRITES / 4, heard).await;
        assert_eq!(heard.expect("the server hears the client late").unwrap(), 7);
        assert!(client.read(&mut [0; 1]).await.unwrap() == 1);
    }
}
