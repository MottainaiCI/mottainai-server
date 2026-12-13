/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

import (
	"strings"
	"testing"
)

func TestS3AndMongoFromEnv(t *testing.T) {
	t.Setenv("MOTTAINAI_STORAGE__TYPE", "s3")
	t.Setenv("MOTTAINAI_STORAGE__S3__ENDPOINT", "silo:9000")
	t.Setenv("MOTTAINAI_STORAGE__S3__SECRET_KEY", "secret")
	t.Setenv("MOTTAINAI_STORAGE__S3__PATH_STYLE", "true")
	t.Setenv("MOTTAINAI_STORAGE__S3__BUCKET_PER_ORG", "true")
	t.Setenv("MOTTAINAI_DB__ENGINE", "mongodb")
	t.Setenv("MOTTAINAI_DB__MONGO_URI", "mongodb://mongo:27017")

	config := NewConfig(nil)
	config.Viper.SetEnvPrefix(MOTTAINAI_ENV_PREFIX)
	config.Viper.AutomaticEnv()
	config.Viper.SetEnvKeyReplacer(strings.NewReplacer(".", "__"))
	config.Viper.SetTypeByDefaultValue(true)
	if err := config.Unmarshal(); err != nil {
		t.Fatal(err)
	}

	s3 := config.GetStorage().GetS3()
	if config.GetStorage().Type != "s3" || s3.Endpoint != "silo:9000" ||
		s3.SecretKey != "secret" || !s3.PathStyle || s3.Bucket != "mottainai" ||
		!s3.BucketPerOrg || s3.BucketPrefix != "mottainai-" {
		t.Fatalf("unexpected storage config %+v", config.GetStorage())
	}
	if config.GetDatabase().DBEngine != "mongodb" ||
		config.GetDatabase().MongoURI != "mongodb://mongo:27017" {
		t.Fatalf("unexpected db config %+v", config.GetDatabase())
	}
}
