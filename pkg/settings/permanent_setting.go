/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

const SYSTEM_SIGNUP_ENABLED = "system.signup"
const SYSTEM_WEBHOOK_ENABLED = "system.webhook"
const SYSTEM_THIRDPARTY_INTEGRATION_ENABLED = "system.thirdparty_integration"
const SYSTEM_WEBHOOK_PR_ENABLED = "system.webhook.pull_request"
const SYSTEM_WEBHOOK_INTERNAL_ONLY = "system.webhook.internal_only"
const SYSTEM_WEBHOOK_DEFAULT_QUEUE = "system.webhook.default_queue"

const SYSTEM_PROTECT_NAMESPACE_OVERWRITE = "system.namespace.protect_overwrite"
const SYSTEM_PROTECT_NAMESPACE_PARALLEL_APPEND = "system.namespace.protect_overwrite.parallel_append"

// This option could be used when user/password verification is
// done from external compoenent or reverse proxy and permit
// to validate only user and ignore password
const SYSTEM_SIGNIN_ONLY_USERVALIDATION = "system.signin_useronly_validation"

const SYSTEM_TASKS_DEFAULT_QUEUE = "system.tasks.default_queue"

// Set this setting to true to enable community mode.
// With this setting is enabled all registered users
// can see all tasks and download task resources.
const SYSTEM_COMMUNITY_ENABLED = "system.community"
