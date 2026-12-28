package patterns

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()

	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))

		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func names(findings []Finding) map[string]Finding {
	result := map[string]Finding{}

	for _, finding := range findings {
		result[finding.Name] = finding
	}

	return result
}

func TestTheParserReadsDeclarationsAndIgnoresCommentsAndStrings(t *testing.T) {
	source := `<?php
declare(strict_types=1);

namespace Library\Lending;

use Library\Catalog\BookRepository as Books;
use Psr\Log\LoggerInterface;

// class Fake extends Nothing {}
/* interface AlsoFake {} */
#[Attribute\Marker]
final readonly class LoanService extends BaseService implements Contracts\Lends, \Countable
{
    private string $text = 'class Hidden {}';

    public function __construct(private Books $books, ?LoggerInterface $logger = null, int $days = 14)
    {
        $name = LoanService::class;
        $other = new class () {};
    }

    public static function make(): static
    {
        return $this;
    }

    abstract protected function due(\DateTimeImmutable|Clock $at): void;
}

enum Status: string
{
    case Open = 'open';
}
`
	classes := parseFile(source, "src/Lending/LoanService.php")

	if len(classes) != 2 {
		t.Fatalf("want 2 declarations, got %d: %+v", len(classes), classes)
	}

	service := classes[0]

	if service.FQN != `Library\Lending\LoanService` || !service.Readonly || service.Kind != "class" {
		t.Errorf("unexpected class: %+v", service)
	}

	if strings.Join(service.Extends, ",") != `Library\Lending\BaseService` {
		t.Errorf("extends: %v", service.Extends)
	}

	if strings.Join(service.Implements, ",") != `Library\Lending\Contracts\Lends,Countable` {
		t.Errorf("implements: %v", service.Implements)
	}

	if strings.Join(service.ConstructorTypes, ",") != `Library\Catalog\BookRepository,Psr\Log\LoggerInterface` {
		t.Errorf("constructor types: %v", service.ConstructorTypes)
	}

	if strings.Join(service.Attributes, ",") != `Library\Lending\Attribute\Marker` {
		t.Errorf("attributes: %v", service.Attributes)
	}

	if make := service.method("make"); make == nil || !make.Static || make.Return != "static" {
		t.Errorf("make: %+v", make)
	}

	if due := service.method("due"); due == nil || !due.Abstract || strings.Join(due.Parameters, ",") != `DateTimeImmutable,Library\Lending\Clock` {
		t.Errorf("due: %+v", due)
	}

	if service.ReturnsThis != 1 {
		t.Errorf("returns this: %d", service.ReturnsThis)
	}

	if classes[1].Kind != "enum" || classes[1].Name != "Status" {
		t.Errorf("enum: %+v", classes[1])
	}
}

func TestFolderFindsThePatternsTheOwnCodeBuilds(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"src/Catalog/BookRepository.php":   `<?php namespace Library\Catalog; class BookRepository extends \Doctrine\Bundle\DoctrineBundle\Repository\ServiceEntityRepository {}`,
		"src/Catalog/AuthorRepository.php": `<?php namespace Library\Catalog; interface AuthorRepository { public function byName(string $name): array; }`,
		"src/Fees/FeeRule.php":             `<?php namespace Library\Fees; interface FeeRule { public function fee(int $days): int; }`,
		"src/Fees/LateFee.php":             `<?php namespace Library\Fees; final class LateFee implements FeeRule { public function fee(int $days): int { return $days; } }`,
		"src/Fees/LostFee.php":             `<?php namespace Library\Fees; final class LostFee implements FeeRule { public function fee(int $days): int { return 20; } }`,
		"src/Fees/NoFee.php":               `<?php namespace Library\Fees; final class NoFee implements FeeRule { public function fee(int $days): int { return 0; } }`,
		"src/Fees/FeeCalculator.php": `<?php namespace Library\Fees;
final class FeeCalculator { public function total(FeeRule $rule, int $days): int { return $rule->fee($days); } }`,
		"src/Fees/CachedFeeRule.php": `<?php namespace Library\Fees;
final class CachedFeeRule implements FeeRule {
    public function __construct(private FeeRule $inner) {}
    public function fee(int $days): int { return $this->inner->fee($days); }
}`,
		"src/Infrastructure/Clock.php": `<?php namespace Library\Infrastructure;
final class Clock {
    private static ?Clock $instance = null;
    private function __construct() {}
    public static function getInstance(): self { return self::$instance ??= new self(); }
}`,
		"config/packages/messenger.yaml": "framework:\n    messenger:\n        failure_transport: failed\n        transports:\n            async:\n                retry_strategy:\n                    max_retries: 3\n",
		// Tests and dependencies are no code of the project's own.
		"tests/Fees/FakeRepository.php":         `<?php namespace Library\Tests; class FakeRepository {} class OtherRepository {}`,
		"vendor/acme/lib/src/ThingAdapter.php":  `<?php namespace Acme; class ThingAdapter implements \Countable {}`,
		"src/Catalog/BookRepositoryTest.php":    `<?php namespace Library\Catalog; class BookProxy implements \Countable {}`,
		"src/Catalog/views/list.blade.php":      `<?php class ListAdapter implements \Countable {}`,
		"src/Fees/fee-rules-explained-here.txt": `class StrategyExplained {}`,
	})

	findings, err := Folder(root)

	if err != nil {
		t.Fatal(err)
	}

	found := names(findings)

	for _, name := range []string{"Repository pattern", "Strategy pattern", "Decorator pattern", "Singleton", "Retry pattern", "Dead letter queue"} {
		if _, ok := found[name]; !ok {
			t.Errorf("%s not found in %+v", name, findings)
		}
	}

	for _, name := range []string{"Adapter pattern", "Proxy pattern", "Factory pattern", "CQRS"} {
		if finding, ok := found[name]; ok {
			t.Errorf("%s found: %+v", name, finding)
		}
	}

	if evidence := found["Dead letter queue"].Evidence; evidence != "1 file, e.g. config/packages/messenger.yaml" {
		t.Errorf("dead letter queue: %s", evidence)
	}

	if evidence := found["Strategy pattern"].Evidence; evidence != "1 interface, e.g. src/Fees/FeeRule.php" {
		t.Errorf("strategy: %s", evidence)
	}

	repositories := found["Repository pattern"]

	if repositories.Count != 2 || repositories.Evidence != "2 classes, e.g. src/Catalog/AuthorRepository.php, src/Catalog/BookRepository.php" {
		t.Errorf("repositories: %+v", repositories)
	}
}

func TestARuleNeedsItsThreshold(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"src/Shelf/ShelfRepository.php": `<?php namespace Library\Shelf; class ShelfRepository {}`,
		"src/Shelf/ShelfService.php":    `<?php namespace Library\Shelf\Service; class ShelfService {}`,
		"src/Shelf/Reader.php":          `<?php namespace Library\Shelf; readonly class Reader {}`,
	})

	findings, err := Folder(root)

	if err != nil {
		t.Fatal(err)
	}

	if len(findings) != 0 {
		t.Errorf("want nothing for single classes, got %+v", findings)
	}
}

// A framework copies its own code into the project (outside vendor) and the project's .gitignore leaves it out; the
// project may also sit in a submodule of the scanned folder.
func TestCodeGitIgnoresIsNotTheProjects(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}

	root := t.TempDir()
	shop := filepath.Join(root, "shop")
	write(t, root, map[string]string{
		"shop/.gitignore":                        "/setup/\n",
		"shop/setup/Model/AccountRepository.php": `<?php namespace Framework\Setup; class AccountRepository {}`,
		"shop/setup/Model/StoreRepository.php":   `<?php namespace Framework\Setup; class StoreRepository {}`,
		"shop/app/Order/OrderRepository.php":     `<?php namespace Shop\Order; class OrderRepository {}`,
	})

	if output, err := exec.Command("git", "init", "-q", shop).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, output)
	}

	findings, err := Folder(root)

	if err != nil {
		t.Fatal(err)
	}

	if found, ok := names(findings)["Repository pattern"]; ok {
		t.Errorf("the ignored copies counted: %+v", found)
	}

	if err := os.Remove(filepath.Join(shop, ".gitignore")); err != nil {
		t.Fatal(err)
	}

	findings, _ = Folder(root)

	if _, ok := names(findings)["Repository pattern"]; !ok {
		t.Error("without the .gitignore the three classes should have shown the pattern")
	}
}

func TestLayersAndContexts(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"src/Lending/Domain/Loan.php":                  `<?php namespace Library\Lending\Domain; final class Loan { public function __construct(private LoanId $id) {} }`,
		"src/Lending/Domain/LoanId.php":                `<?php namespace Library\Lending\Domain\ValueObject; final readonly class LoanId {}`,
		"src/Lending/Domain/LoanRepository.php":        `<?php namespace Library\Lending\Domain; interface LoanRepository {}`,
		"src/Lending/Application/LendBook.php":         `<?php namespace Library\Lending\Application; final class LendBook {}`,
		"src/Lending/Infrastructure/SqlLoans.php":      `<?php namespace Library\Lending\Infrastructure; use Doctrine\DBAL\Connection; final class SqlLoans {}`,
		"src/Membership/Domain/Member.php":             `<?php namespace Library\Membership\Domain; final class Member {}`,
		"src/Membership/Domain/MemberJoined.php":       `<?php namespace Library\Membership\Domain\Event; final class MemberJoined {}`,
		"src/Membership/Domain/BookReturned.php":       `<?php namespace Library\Membership\Domain\Event; final class BookReturned {}`,
		"src/Membership/Application/Ports/Mailer.php":  `<?php namespace Library\Membership\Application\Ports; interface Mailer {}`,
		"src/Membership/Infrastructure/Adapters/X.php": `<?php namespace Library\Membership\Infrastructure\Adapters; final class SmtpMailer implements \Library\Membership\Application\Ports\Mailer {}`,
	})

	findings, err := Folder(root)

	if err != nil {
		t.Fatal(err)
	}

	found := names(findings)

	for _, name := range []string{"Clean Architecture", "Domain-Driven Design", "Bounded context", "Domain events", "Hexagonal Architecture"} {
		if _, ok := found[name]; !ok {
			t.Errorf("%s not found in %+v", name, findings)
		}
	}

	if found["Bounded context"].Evidence[:10] != "2 contexts" {
		t.Errorf("contexts: %+v", found["Bounded context"])
	}

	// A domain importing a framework is no clean architecture.
	write(t, root, map[string]string{
		"src/Lending/Domain/Fine.php": `<?php namespace Library\Lending\Domain; use Illuminate\Database\Eloquent\Model; final class Fine extends Model {}`,
	})

	findings, _ = Folder(root)

	if _, ok := names(findings)["Clean Architecture"]; ok {
		t.Errorf("clean architecture despite a framework in the domain")
	}
}

func TestFrameworkSkeletonsAndConsoleCommandsDoNotCount(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"app/Http/Middleware/TrimStrings.php":   `<?php namespace App\Http\Middleware; use Closure; class TrimStrings { public function handle($request, Closure $next) {} }`,
		"app/Http/Middleware/TrustProxies.php":  `<?php namespace App\Http\Middleware; use Closure; class TrustProxies { public function handle($request, Closure $next) {} }`,
		"app/Console/Commands/SyncCommand.php":  `<?php namespace App\Console\Commands; use Illuminate\Console\Command; class SyncCommand extends Command {}`,
		"app/Console/Commands/PruneCommand.php": `<?php namespace App\Console\Commands; use Illuminate\Console\Command; class PruneCommand extends Command {}`,
		"app/Jobs/SendReminder.php":             `<?php namespace App\Jobs; use Illuminate\Contracts\Queue\ShouldQueue; class SendReminder implements ShouldQueue { public $tries = 3; }`,
	})

	findings, err := Folder(root)

	if err != nil {
		t.Fatal(err)
	}

	found := names(findings)

	for _, name := range []string{"Middleware pattern", "Command pattern"} {
		if _, ok := found[name]; ok {
			t.Errorf("%s found: %+v", name, found[name])
		}
	}

	if _, ok := found["Retry pattern"]; !ok {
		t.Errorf("the job's tries are a retry: %+v", findings)
	}

	write(t, root, map[string]string{
		"app/Http/Middleware/SetLocale.php": `<?php namespace App\Http\Middleware; use Closure; class SetLocale { public function handle($request, Closure $next) {} }`,
	})

	findings, _ = Folder(root)

	if _, ok := names(findings)["Middleware pattern"]; !ok {
		t.Errorf("an own middleware counts: %+v", findings)
	}
}

func TestStrippedKeepsAttributesAndBlanksHeredocs(t *testing.T) {
	source := "<?php\n#[Route('/x')]\n# a comment class Fake {}\n$sql = <<<SQL\n  class Fake {}\n  SQL;\nclass Real {}\n"
	classes := parseFile(source, "a.php")

	if len(classes) != 1 || classes[0].Name != "Real" {
		t.Fatalf("want only Real, got %+v", classes)
	}

	if strings.Count(stripped(source), "\n") != strings.Count(source, "\n") {
		t.Errorf("line breaks not kept")
	}
}
