use crate::controller::{ControllerError, FriendControllerImpl, FriendMethods, FriendPorts};
use crate::types::accept_request::AcceptRequest;
use crate::types::chat::Chat;
use crate::types::chat_event::ChatEvent;
use crate::types::event_stream;
use crate::types::events::Events;
use crate::types::friend::Friend;
use crate::types::subject::Subject;

impl FriendMethods for FriendControllerImpl {
    fn accept(&self, ports: &FriendPorts, subject: Subject, input: AcceptRequest) -> Result<Friend, ControllerError> {
        if subject.id == input.id {
            return Err(ControllerError::request_is_yours());
        }

        let chat = ports
            .chat_store
            .get_by_reference(&input.id)?
            .ok_or_else(|| ControllerError::chat_is_unknown(&input.id))?;

        Ok(Friend {
            account_id: subject.id,
            chat_id: chat.id,
        })
    }

    fn drop_old_requests(&self, ports: &FriendPorts) -> Result<(), ControllerError> {
        Ok(ports.pass_store.delete("old")?)
    }

    fn forget(&self, _ports: &FriendPorts, _input: Events) -> Result<(), ControllerError> {
        Ok(())
    }

    fn list(&self, ports: &FriendPorts) -> Result<Vec<Chat>, ControllerError> {
        Ok(ports.chat_store.page_all(None, None)?)
    }

    fn watch(&self, ports: &FriendPorts, input: AcceptRequest) -> Result<event_stream::Events<ChatEvent>, ControllerError> {
        Ok(ports.chat_event_subscribe.subscribe(&input.id)?)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::controller::ErrorKind;
    use crate::port::chat_event_subscribe::MockChatEventSubscribe;
    use crate::port::chat_store::{ChatStoreError, MockChatStore};
    use crate::port::clock::MockClock;
    use crate::port::identity_client::MockIdentityClient;
    use crate::port::pass_store::MockPassStore;

    fn accept(chats: MockChatStore) -> Result<Friend, ControllerError> {
        let ports = FriendPorts {
            chat_event_subscribe: &MockChatEventSubscribe::new(),
            chat_store: &chats,
            clock: &MockClock::new(),
            identity_client: &MockIdentityClient::new(),
            pass_store: &MockPassStore::new(),
        };

        FriendControllerImpl.accept(
            &ports,
            Subject { id: "bob".to_string() },
            AcceptRequest { id: "a\nb".to_string() },
        )
    }

    #[test]
    fn a_declared_error_carries_its_kind_and_prints_the_value_in_one_line() {
        let mut chats = MockChatStore::new();
        chats.expect_get_by_reference().returning(|_| Ok(None));

        let error = accept(chats).unwrap_err();

        assert_eq!(error.kind(), ErrorKind::NotFound);
        assert_eq!(error.to_string(), r#"no chat has the reference "a\nb""#);
    }

    #[test]
    fn the_error_of_a_port_is_a_runtime_error_and_keeps_its_cause() {
        let mut chats = MockChatStore::new();
        chats.expect_get_by_reference().returning(|_| {
            Err(ChatStoreError::Lookup {
                by: "reference".to_string(),
                value: "a".to_string(),
                source: "disk full".into(),
            })
        });

        let error = accept(chats).unwrap_err();

        assert_eq!(error.kind(), ErrorKind::Runtime);
        assert_eq!(std::error::Error::source(&error).unwrap().to_string(), "disk full");
    }
}
