package usecase

import (
	"context"
	"log"
	"sync"

	"s7-go-course-final/services/ledger/internal/domain"
)

// Параметры конкурентного массового добавления транзакций.
const (
	// defaultBulkWorkers — число воркеров, если клиент не задал его явно.
	defaultBulkWorkers = 4
	// maxBulkWorkers — верхняя граница пула, чтобы пачка не открывала слишком
	// много одновременных соединений к PostgreSQL.
	maxBulkWorkers = 16
)

// BulkAddTransactions добавляет пачку транзакций конкурентно.
//
// Алгоритм — классический worker pool на каналах:
//   - задачи складываются в буферизованный канал jobs (по одной на транзакцию),
//     поэтому продюсер не блокируется и порядок входных элементов сохраняется;
//   - фиксированный пул горутин читает задачи и вызывает AddTransaction;
//   - результаты складываются в канал results по индексу, что позволяет собрать
//     ответ в исходном порядке независимо от того, какой воркер завершился первым;
//   - отмена контекста (например, клиент закрыл соединение) прерывает обработку:
//     воркеры пропускают оставшиеся задачи, не создавая лишних записей.
//
// Ограничение параллелизма (workers) защищает и БД, и сам сервис от
// неконтролируемого роста числа соединений. Возвращаемая ошибка всегда nil:
// неудачи по отдельным элементам попадают в ImportResult.Errors с индексом
// элемента (нумерация с 1), как и в последовательном импорте.
func (s *Service) BulkAddTransactions(ctx context.Context, txs []domain.Transaction, workers int) (ImportResult, error) {
	result := ImportResult{
		Imported: make([]domain.Transaction, 0, len(txs)),
		Errors:   make([]ImportError, 0),
	}
	if len(txs) == 0 {
		return result, nil
	}

	workers = normalizeBulkWorkers(workers, len(txs))

	type job struct {
		index int
		tx    domain.Transaction
	}
	type outcome struct {
		index int
		tx    domain.Transaction
		err   error
	}

	jobs := make(chan job, len(txs))
	for i, tx := range txs {
		jobs <- job{index: i, tx: tx}
	}
	close(jobs)

	results := make(chan outcome, len(txs))

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for j := range jobs {
				if err := ctx.Err(); err != nil {
					results <- outcome{index: j.index, err: err}
					continue
				}
				saved, err := s.addTransaction(ctx, j.tx)
				results <- outcome{index: j.index, tx: saved, err: err}
			}
		}()
	}

	wg.Wait()
	close(results)

	// Раскладываем результаты по индексам, чтобы ответ шёл в порядке входа.
	outcomes := make([]outcome, len(txs))
	for o := range results {
		outcomes[o.index] = o
	}

	for _, o := range outcomes {
		if o.err != nil {
			result.Errors = append(result.Errors, ImportError{Index: o.index + 1, Message: o.err.Error()})
			continue
		}
		result.Imported = append(result.Imported, o.tx)
	}

	if err := ctx.Err(); err != nil {
		log.Printf("bulk import interrupted: processed %d of %d, %v",
			len(result.Imported)+len(result.Errors), len(txs), err)
	}

	s.invalidateReports(ctx)
	return result, nil
}

// normalizeBulkWorkers приводит число воркеров к допустимому диапазону:
// по умолчанию defaultBulkWorkers, не меньше 1, не больше maxBulkWorkers и не
// больше числа задач.
func normalizeBulkWorkers(workers, tasks int) int {
	if workers <= 0 {
		workers = defaultBulkWorkers
	}
	if workers > maxBulkWorkers {
		workers = maxBulkWorkers
	}
	if workers > tasks {
		workers = tasks
	}
	return workers
}
