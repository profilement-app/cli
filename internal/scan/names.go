package scan

import (
	"regexp"
	"strings"
)

// knownNames are the names people write for well-known packages, per ecosystem; a key ending in "*" matches every
// package starting with it ("symfony/*"). Anything else gets a name from the package itself (fallbackName()), which
// Profilement matches against its catalog as it is, and by the package name too.
var knownNames = map[string]map[string]string{
	"composer": {
		"laravel/framework": "Laravel", "symfony/symfony": "Symfony", "symfony/framework-bundle": "Symfony",
		"livewire/livewire": "Livewire", "livewire/flux": "Flux UI", "phpunit/phpunit": "PHPUnit", "phpstan/phpstan": "PHPStan",
		"larastan/larastan": "Larastan", "friendsofphp/php-cs-fixer": "PHP-CS-Fixer", "squizlabs/php_codesniffer": "PHP_CodeSniffer",
		"doctrine/orm": "Doctrine", "doctrine/dbal": "Doctrine DBAL", "twig/twig": "Twig", "guzzlehttp/guzzle": "Guzzle",
		"monolog/monolog": "Monolog", "magento/product-community-edition": "Magento", "magento/product-enterprise-edition": "Adobe Commerce",
		"shopware/core": "Shopware", "shopware/platform": "Shopware", "pimcore/pimcore": "Pimcore", "drupal/core": "Drupal",
		"drupal/core-recommended": "Drupal", "typo3/cms-core": "TYPO3", "laravel/sanctum": "Laravel Sanctum",
		"laravel/horizon": "Laravel Horizon", "laravel/octane": "Laravel Octane", "laravel/pint": "Laravel Pint",
		"laravel/sail": "Laravel Sail", "laravel/passport": "Laravel Passport", "laravel/scout": "Laravel Scout",
		"laravel/socialite": "Laravel Socialite", "laravel/telescope": "Laravel Telescope", "laravel/tinker": "Laravel Tinker",
		"pestphp/pest": "Pest", "mockery/mockery": "Mockery", "rector/rector": "Rector", "vimeo/psalm": "Psalm",
		"api-platform/core": "API Platform", "slim/slim": "Slim", "cakephp/cakephp": "CakePHP", "yiisoft/yii2": "Yii",
		"codeigniter4/framework": "CodeIgniter", "predis/predis": "Predis", "elasticsearch/elasticsearch": "Elasticsearch",
		"opensearch-project/opensearch-php": "OpenSearch", "aws/aws-sdk-php": "AWS SDK for PHP", "stripe/stripe-php": "Stripe",
		"sylius/sylius": "Sylius", "oro/platform": "OroPlatform", "contao/core-bundle": "Contao", "neos/neos": "Neos",
		"craftcms/cms": "Craft CMS", "sulu/sulu": "Sulu", "akeneo/pim-community-dev": "Akeneo PIM", "behat/behat": "Behat",
		"codeception/codeception": "Codeception", "deployer/deployer": "Deployer", "spatie/laravel-permission": "Laravel Permission",
		"filament/filament": "Filament", "inertiajs/inertia-laravel": "Inertia.js", "nesbot/carbon": "Carbon",
		"league/flysystem": "Flysystem", "phpoffice/phpspreadsheet": "PhpSpreadsheet", "dompdf/dompdf": "Dompdf",
		"mpdf/mpdf": "mPDF", "tecnickcom/tcpdf": "TCPDF", "swiftmailer/swiftmailer": "Swift Mailer", "phpmailer/phpmailer": "PHPMailer",
		"ramsey/uuid": "ramsey/uuid", "firebase/php-jwt": "JWT", "lcobucci/jwt": "JWT", "league/oauth2-server": "OAuth 2.0",
		"php-amqplib/php-amqplib": "RabbitMQ", "anthropic-ai/sdk": "Anthropic API", "openai-php/client": "OpenAI API",
		"symfony/*": "Symfony", "doctrine/*": "Doctrine", "doctrine/migrations": "Doctrine Migrations",
		"doctrine/doctrine-migrations-bundle": "Doctrine Migrations", "akeneo/*": "Akeneo", "shopware/*": "Shopware",
		"vin-sw/shopware-sdk": "Shopware Admin API", "easycorp/easyadmin-bundle": "EasyAdmin", "nelmio/cors-bundle": "CORS",
		"twig/*": "Twig", "league/flysystem*": "Flysystem", "phpstan/*": "PHPStan", "phpstan/phpdoc-parser": "PHPDoc",
		"phpdocumentor/*": "PHPDoc", "gedmo/doctrine-extensions": "Doctrine Extensions",
		"stof/doctrine-extensions-bundle": "Doctrine Extensions", "cweagans/composer-patches": "Composer patches",
		"symfony/mailer": "Symfony Mailer", "symfony/messenger": "Symfony Messenger", "symfony/ux-*": "Symfony UX",
		"api-platform/*": "API Platform", "sentry/*": "Sentry", "knplabs/knp-paginator-bundle": "KnpPaginatorBundle",
		"friendsofsymfony/rest-bundle": "FOSRestBundle", "lexik/jwt-authentication-bundle": "JWT",
		"sylius/*": "Sylius", "pimcore/*": "Pimcore", "spryker/*": "Spryker", "oro/*": "OroPlatform",
		"guzzlehttp/*": "Guzzle", "symfony/monolog-bundle": "Monolog", "php-http/*": "HTTPlug",
		// Magento's modules, themes and language packs (also its community's translations) belong to Magento.
		"magento/*": "Magento", "community-engineering/language-*": "Magento",
		"allure-framework/*": "Allure Report", "se/selenium-server-standalone": "Selenium",
		"php-webdriver/webdriver": "Selenium", "facebook/webdriver": "Selenium",
		"codeception/*": "Codeception", "laravel/ui": "Laravel UI", "maatwebsite/excel": "Laravel Excel",
		"yajra/laravel-datatables*": "Laravel DataTables", "socialiteproviders/*": "Laravel Socialite",
		// The PHP standards a project programs against (its code imports their interfaces).
		"psr/log": "PSR-3", "psr/cache": "PSR-6", "psr/http-message": "PSR-7", "psr/container": "PSR-11", "psr/link": "PSR-13",
		"psr/event-dispatcher": "PSR-14", "psr/http-server-handler": "PSR-15", "psr/http-server-middleware": "PSR-15",
		"psr/simple-cache": "PSR-16", "psr/http-factory": "PSR-17", "psr/http-client": "PSR-18", "psr/clock": "PSR-20",
		// Symfony's bridges to services.
		"symfony/sendgrid-mailer": "SendGrid", "symfony/mailchimp-mailer": "Mailchimp", "symfony/amazon-mailer": "Amazon SES",
		"symfony/mailgun-mailer": "Mailgun", "symfony/postmark-mailer": "Postmark", "symfony/brevo-mailer": "Brevo",
		"symfony/mailjet-mailer": "Mailjet", "symfony/amqp-messenger": "RabbitMQ", "symfony/redis-messenger": "Redis",
		"fakerphp/faker": "Faker", "laravel/pail": "Laravel Pail", "nunomaduro/collision": "Collision",
		"nikic/php-parser": "PHP-Parser",
	},
	"npm": {
		"react": "React", "react-dom": "React", "vue": "Vue.js", "@angular/core": "Angular", "@angular/*": "Angular",
		"@angular/material": "Angular Material", "@angular/cdk": "Angular CDK", "@angular-devkit/*": "Angular", "@vitejs/*": "Vite",
		// Angular's and TypeScript's runtime helpers, whose versions are their own (addOns).
		"zone.js": "Angular", "tslib": "TypeScript", "svelte": "Svelte", "next": "Next.js",
		"nuxt": "Nuxt", "typescript": "TypeScript", "vite": "Vite", "webpack": "webpack", "tailwindcss": "Tailwind CSS",
		"bootstrap": "Bootstrap", "jquery": "jQuery", "axios": "Axios", "express": "Express", "@nestjs/core": "NestJS",
		"jest": "Jest", "vitest": "Vitest", "@playwright/test": "Playwright", "playwright": "Playwright", "cypress": "Cypress",
		"eslint": "ESLint", "prettier": "Prettier", "sass": "Sass", "node-sass": "Sass", "less": "Less", "redux": "Redux",
		"@reduxjs/toolkit": "Redux", "rxjs": "RxJS", "lodash": "Lodash", "alpinejs": "Alpine.js", "daisyui": "daisyUI",
		"three": "three.js", "d3": "D3.js", "chart.js": "Chart.js", "socket.io": "Socket.IO", "graphql": "GraphQL",
		"@apollo/client": "Apollo Client", "@apollo/server": "Apollo Server", "mongoose": "Mongoose", "prisma": "Prisma",
		"@prisma/client": "Prisma", "sequelize": "Sequelize", "typeorm": "TypeORM", "storybook": "Storybook",
		"electron": "Electron", "react-native": "React Native", "@capacitor/core": "Capacitor", "@ionic/core": "Ionic",
		"gsap": "GSAP", "@vue/cli-service": "Vue CLI", "pinia": "Pinia", "vuex": "Vuex", "@tanstack/react-query": "TanStack Query",
		"zustand": "Zustand", "@mui/material": "Material UI", "antd": "Ant Design", "@emotion/react": "Emotion",
		"styled-components": "styled-components", "gatsby": "Gatsby", "astro": "Astro", "remix": "Remix", "@remix-run/react": "Remix",
		"solid-js": "SolidJS", "preact": "Preact", "lit": "Lit", "stimulus": "Stimulus", "@hotwired/turbo": "Turbo",
		"htmx.org": "htmx", "knockout": "Knockout", "backbone": "Backbone.js", "ember-source": "Ember.js", "mocha": "Mocha",
		"chai": "Chai", "karma": "Karma", "jasmine-core": "Jasmine", "@testing-library/react": "Testing Library",
		"puppeteer": "Puppeteer", "webdriverio": "WebdriverIO", "esbuild": "esbuild", "rollup": "Rollup", "parcel": "Parcel",
		"gulp": "gulp", "grunt": "Grunt", "babel-loader": "Babel", "@babel/core": "Babel", "stylelint": "Stylelint",
		"husky": "Husky", "lerna": "Lerna", "nx": "Nx", "turbo": "Turborepo", "fastify": "Fastify", "koa": "Koa",
		"hapi": "hapi", "@hapi/hapi": "hapi", "pg": "PostgreSQL", "mysql2": "MySQL", "redis": "Redis", "ioredis": "Redis",
		"kafkajs": "Apache Kafka", "amqplib": "RabbitMQ", "openai": "OpenAI API", "@anthropic-ai/sdk": "Anthropic API",
		"@sentry/browser": "Sentry", "@sentry/node": "Sentry", "@tailwindcss/*": "Tailwind CSS", "font-awesome": "Font Awesome",
		"@fortawesome/*": "Font Awesome", "@tiptap/*": "Tiptap", "@types/*": "TypeScript", "@elastic/*": "Elasticsearch",
		"helmet": "Helmet", "cors": "CORS",
	},
	"pypi": {
		"django": "Django", "flask": "Flask", "fastapi": "FastAPI", "pandas": "pandas", "numpy": "NumPy", "scipy": "SciPy",
		"scikit-learn": "scikit-learn", "tensorflow": "TensorFlow", "torch": "PyTorch", "pytest": "pytest", "celery": "Celery",
		"sqlalchemy": "SQLAlchemy", "requests": "Requests", "pydantic": "Pydantic", "matplotlib": "Matplotlib",
		"jupyter": "Jupyter", "notebook": "Jupyter", "langchain": "LangChain", "boto3": "AWS SDK for Python (Boto3)",
		"openai": "OpenAI API", "anthropic": "Anthropic API", "transformers": "Hugging Face Transformers", "keras": "Keras",
		"djangorestframework": "Django REST framework", "alembic": "Alembic", "gunicorn": "Gunicorn", "uvicorn": "Uvicorn",
		"black": "Black", "ruff": "Ruff", "mypy": "mypy", "flake8": "Flake8", "airflow": "Apache Airflow",
		"apache-airflow": "Apache Airflow", "pyspark": "Apache Spark", "streamlit": "Streamlit", "polars": "Polars",
		"whitenoise": "WhiteNoise", "reportlab": "ReportLab", "pypdf": "PyPDF",
	},
	"go": {
		"github.com/gin-gonic/gin": "Gin", "github.com/labstack/echo/*": "Echo", "gorm.io/gorm": "GORM",
		"github.com/spf13/cobra": "Cobra", "github.com/stretchr/testify": "Testify", "github.com/gofiber/fiber/*": "Fiber",
		"google.golang.org/grpc": "gRPC", "github.com/prometheus/client_golang": "Prometheus",
		"k8s.io/client-go": "Kubernetes", "github.com/aws/aws-sdk-go-v2": "AWS SDK for Go",
	},
	"maven": {
		"org.springframework.boot:*": "Spring Boot", "org.springframework:*": "Spring Framework", "org.hibernate:*": "Hibernate",
		"org.hibernate.orm:*": "Hibernate", "junit:junit": "JUnit", "org.junit.jupiter:*": "JUnit", "org.mockito:*": "Mockito",
		"org.projectlombok:lombok": "Lombok", "com.fasterxml.jackson.core:*": "Jackson", "org.apache.kafka:*": "Apache Kafka",
		"io.quarkus:*": "Quarkus", "io.quarkus.platform:quarkus-bom": "Quarkus", "io.quarkus.platform:*": "Quarkus",
		"org.postgresql:postgresql": "PostgreSQL", "com.mysql:mysql-connector-j": "MySQL", "mysql:mysql-connector-java": "MySQL",
		"org.mariadb.jdbc:*": "MariaDB", "io.micronaut:*": "Micronaut", "org.springframework.cloud:*": "Spring Cloud",
		"org.springframework.security:*": "Spring Security", "org.apache.camel:*": "Apache Camel", "org.liquibase:*": "Liquibase",
		"org.flywaydb:*": "Flyway", "org.testcontainers:*": "Testcontainers", "io.rest-assured:*": "REST Assured",
		"org.seleniumhq.selenium:*": "Selenium", "org.apache.logging.log4j:*": "Log4j", "ch.qos.logback:*": "Logback",
		"org.junit:*": "JUnit", "org.junit.platform:*": "JUnit", "io.ktor:*": "Ktor", "org.jetbrains.kotlin:*": "Kotlin",
		"org.jetbrains.kotlinx:kotlinx-coroutines-*": "Kotlin Coroutines", "org.jetbrains.kotlinx:kotlinx-serialization-*": "kotlinx.serialization",
		"com.zaxxer:hikaricp": "HikariCP", "org.jooq:*": "jOOQ", "com.squareup.okhttp3:*": "OkHttp", "org.jsoup:jsoup": "jsoup",
		// Magnolia's bundle gives the platform's version (its modules have versions of their own, otherVersions).
		"info.magnolia.bundle:magnolia-bundle-parent": "Magnolia", "info.magnolia*": "Magnolia",
		// Quarkus's LangChain4j extension has versions of its own (otherVersions).
		"dev.langchain4j:*": "LangChain4j", "io.quarkiverse.langchain4j:*": "LangChain4j", "org.apache.pdfbox:*": "Apache PDFBox",
		"org.keycloak:*": "Keycloak", "org.duckdb:duckdb_jdbc": "DuckDB",
	},
	"gradle-plugin": {
		"org.springframework.boot": "Spring Boot", "org.jetbrains.kotlin.jvm": "Kotlin", "com.android.application": "Android",
		"org.jetbrains.kotlin.android": "Kotlin", "io.quarkus": "Quarkus", "io.ktor.plugin": "Ktor",
		"org.jetbrains.kotlin.multiplatform": "Kotlin Multiplatform", "org.jetbrains.kotlin.plugin.serialization": "kotlinx.serialization",
	},
	"nuget": {
		"microsoft.aspnetcore.*": "ASP.NET Core", "microsoft.entityframeworkcore*": "Entity Framework Core", "xunit": "xUnit.net",
		"nunit": "NUnit", "newtonsoft.json": "Json.NET", "serilog*": "Serilog", "automapper*": "AutoMapper", "moq": "Moq",
		"mediatr": "MediatR", "dapper": "Dapper", "fluentvalidation*": "FluentValidation", "masstransit*": "MassTransit",
		"polly": "Polly", "swashbuckle.aspnetcore*": "Swagger",
		// The products' own packages (an extension's version is its own: otherVersions) and .NET's parts.
		"automapper": "AutoMapper", "mediatr*": "MediatR", "xunit*": "xUnit.net", "microsoft.extensions.*": ".NET",
		"stackexchange.redis": "StackExchange.Redis", "microsoft.net.test.sdk": "VSTest", "fluentassertions": "FluentAssertions",
		"mailkit": "MailKit", "mimekit": "MimeKit", "mapster*": "Mapster", "questpdf": "QuestPDF", "npgsql": "Npgsql",
		"npgsql.*": "Npgsql", "testcontainers*": "Testcontainers", "skiasharp*": "SkiaSharp", "harfbuzzsharp*": "SkiaSharp",
		"aspire.*": ".NET Aspire", "opentelemetry": "OpenTelemetry", "opentelemetry.*": "OpenTelemetry",
		"riok.mapperly": "Mapperly", "scalar.aspnetcore": "Scalar", "hangfire*": "Hangfire", "quartz*": "Quartz.NET", "nlog*": "NLog", "bogus": "Bogus", "refit*": "Refit",
	},
	"rubygems": {
		"rails": "Ruby on Rails", "rspec": "RSpec", "rspec-rails": "RSpec", "sidekiq": "Sidekiq", "devise": "Devise",
		"puma": "Puma", "sinatra": "Sinatra", "capybara": "Capybara", "rubocop": "RuboCop", "pg": "PostgreSQL",
	},
	"cargo": {
		"tokio": "Tokio", "serde": "Serde", "actix-web": "Actix Web", "axum": "Axum", "rocket": "Rocket", "diesel": "Diesel",
		"sqlx": "SQLx", "clap": "clap", "reqwest": "reqwest", "hyper": "Hyper",
		// Clients of a database or format (cargoClients: their versions are the crates' own).
		"serde_json": "Serde", "mysql": "MySQL", "mysql_async": "MySQL", "rusqlite": "SQLite", "postgres": "PostgreSQL",
		"tokio-postgres": "PostgreSQL", "redis": "Redis",
	},
}

// addOns are packages named after a product whose own version is not the product's ("nelmio/cors-bundle" 2.6 is no
// CORS 2.6, "phpstan/phpdoc-parser" 2.3 no PHPDoc 2.3, the client "pg" 8 no PostgreSQL 8). Not npm's "redis": the
// Docker image of that name gives Redis's own version, and packages are not told apart by their ecosystem here.
var addOns = map[string]bool{
	"vin-sw/shopware-sdk": true, "nelmio/cors-bundle": true, "cweagans/composer-patches": true, "phpstan/phpdoc-parser": true,
	"stof/doctrine-extensions-bundle": true, "lexik/jwt-authentication-bundle": true, "firebase/php-jwt": true,
	"lcobucci/jwt": true, "league/oauth2-server": true, "php-amqplib/php-amqplib": true, "anthropic-ai/sdk": true,
	"openai-php/client": true, "stripe/stripe-php": true, "pg": true, "mysql2": true, "ioredis": true,
	"kafkajs": true, "amqplib": true, "openai": true, "@anthropic-ai/sdk": true, "anthropic": true, "zone.js": true,
	"tslib": true,
	// Symfony's packages with versions of their own (its components share Symfony's).
	"symfony/flex": true, "symfony/maker-bundle": true, "symfony/monolog-bundle": true, "symfony/webpack-encore-bundle": true,
	"symfony/stimulus-bundle": true, "symfony/panther": true, "php-webdriver/webdriver": true, "facebook/webdriver": true, "cors": true,
	"org.postgresql:postgresql": true, "com.mysql:mysql-connector-j": true, "mysql:mysql-connector-java": true,
	// Kotlin's compiler plugin for kotlinx.serialization carries Kotlin's version, not the library's.
	"org.jetbrains.kotlin.plugin.serialization": true,
	// The standards' interface packages (psr/log 3 is no PSR-3 version) and Symfony's bridges to services.
	"psr/log": true, "psr/cache": true, "psr/http-message": true, "psr/container": true, "psr/link": true,
	"psr/event-dispatcher": true, "psr/http-server-handler": true, "psr/http-server-middleware": true,
	"psr/simple-cache": true, "psr/http-factory": true, "psr/http-client": true, "psr/clock": true,
	"symfony/sendgrid-mailer": true, "symfony/mailchimp-mailer": true, "symfony/amazon-mailer": true,
	"symfony/mailgun-mailer": true, "symfony/postmark-mailer": true, "symfony/brevo-mailer": true,
	"symfony/mailjet-mailer": true, "symfony/amqp-messenger": true, "symfony/redis-messenger": true,
}

// otherVersions are families whose packages have version numbers of their own (doctrine/doctrine-bundle 2.19 beside
// doctrine/orm 3.7, phpstan/extension-installer 1.4 beside phpstan/phpstan 2.1, symfony/polyfill-mbstring 1.33 beside
// Symfony 7): only a package knownNames names exactly gives the product's version.
var otherVersions = []string{"doctrine/", "akeneo/", "phpstan/", "phpdocumentor/", "league/flysystem", "sentry/", "pimcore/", "spryker/", "oro/", "symfony/polyfill", "guzzlehttp/", "php-http/", "@tailwindcss/", "@fortawesome/", "magento/", "community-engineering/", "allure-framework/", "codeception/", "yajra/", "socialiteproviders/", "@types/", "@elastic/", "org.mariadb.jdbc:", "info.magnolia",
	"automapper.", "mediatr.", "xunit.", "microsoft.extensions.", "@angular-devkit/", "swashbuckle.", "harfbuzzsharp",
	"npgsql.", "mapster.", "@vitejs/", "opentelemetry.", "io.quarkiverse."}

// versionless says a package's version is not its product's (addOns, otherVersions).
func versionless(pkg string) bool {
	if pkg == "" {
		return false
	}

	if addOns[pkg] {
		return true
	}

	for _, names := range knownNames {
		if _, ok := names[pkg]; ok {
			return false
		}
	}

	for _, prefix := range otherVersions {
		if strings.HasPrefix(pkg, prefix) {
			return true
		}
	}

	return false
}

// genericParts say nothing about a product ("laravel/framework", "@angular/core"): the vendor names it then.
var genericParts = map[string]bool{
	"framework": true, "core": true, "cli": true, "sdk": true, "client": true, "bundle": true, "library": true, "lib": true,
	"php": true, "api": true, "common": true, "base": true, "server": true, "main": true,
}

var majorSuffix = regexp.MustCompile(`^v\d+$`)

// displayName is the name people write for a package: a known one, else one made from the package.
func displayName(ecosystem, pkg string) string {
	name, _ := knownName(ecosystem, pkg)

	return name
}

// knownName is the name of a package knownNames covers (exactly or by a prefix), with true; else one made from the
// package (fallbackName()), with false.
func knownName(ecosystem, pkg string) (string, bool) {
	known := knownNames[ecosystem]

	if name, ok := known[pkg]; ok {
		return name, true
	}

	// The longest prefix wins (a map's order is random).
	best, bestLength := "", -1

	for key, name := range known {
		if prefix, ok := strings.CutSuffix(key, "*"); ok && strings.HasPrefix(pkg, prefix) && len(prefix) > bestLength {
			best, bestLength = name, len(prefix)
		}
	}

	if bestLength >= 0 {
		return best, true
	}

	return fallbackName(pkg), false
}

// fallbackName is a package's own part ("guzzlehttp/guzzle" → "guzzle", "github.com/x/y/v2" → "y",
// "org.slf4j:slf4j-api" → "slf4j-api"), its vendor when that part is generic; a scoped npm package's scope
// ("@tiptap/pm" → "tiptap", "@tailwindcss/vite" → "tailwindcss": its plugins and parts belong to the scope's product).
func fallbackName(pkg string) string {
	if scope, _, ok := strings.Cut(strings.TrimPrefix(pkg, "@"), "/"); ok && strings.HasPrefix(pkg, "@") {
		return scope
	}

	parts := strings.FieldsFunc(pkg, func(r rune) bool { return r == '/' || r == ':' })

	for len(parts) > 1 && majorSuffix.MatchString(parts[len(parts)-1]) {
		parts = parts[:len(parts)-1]
	}

	if len(parts) == 0 {
		return pkg
	}

	last := parts[len(parts)-1]

	if genericParts[last] && len(parts) > 1 {
		return parts[len(parts)-2]
	}

	return last
}
