use crate::controller::{ControllerError, PlayerController, PlayerControllerImpl};
use crate::types::player::Player;
use crate::types::put_player::PutPlayer;

impl PlayerController for PlayerControllerImpl {
    fn put(&self, input: PutPlayer) -> Result<Player, ControllerError> {
        Ok(Player {
            alias: input.alias,
            part: input.part,
            word: input.word,
            blank: input.blank,
            solid: input.solid,
            punctuation: input.punctuation,
            letters: input.letters,
            remark: input.remark,
            labels: input.labels,
            homes: input.homes,
            castle: input.castle,
            places_by_name: input.places_by_name,
            scores: input.scores,
        })
    }
}
