CREATE TABLE user_place_settings (
    user_id bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    home_place_id bigint REFERENCES saved_places(id) ON DELETE SET NULL,
    work_place_id bigint REFERENCES saved_places(id) ON DELETE SET NULL
);

CREATE INDEX user_place_settings_home_idx ON user_place_settings (home_place_id);
CREATE INDEX user_place_settings_work_idx ON user_place_settings (work_place_id);
