package contacts

import (
	"bytes"
	"context"
	"time"
	_ "time/tzdata" // Часовой пояс выгрузки нужен и в минимальном контейнере.

	"github.com/xuri/excelize/v2"
)

var exportLocation = loadExportLocation()

func loadExportLocation() *time.Location {
	location, err := time.LoadLocation("Asia/Yekaterinburg")

	if err != nil {
		panic("не удалось загрузить часовой пояс выгрузки")
	}

	return location
}

type ExportSource interface {
	ExportUpperBound(context.Context) (int32, error)
	ExportBatch(context.Context, int32, int32) ([]Row, error)
}

func ExportWorkbook(ctx context.Context, repo ExportSource) (*bytes.Buffer, error) {
	book := excelize.NewFile()
	defer book.Close()

	const sheet = "Contacts"

	if err := book.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}

	style, err := book.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true},
		Fill: excelize.Fill{
			Type:    "pattern",
			Pattern: 1,
			Color:   []string{"E0E0E0"},
		},
	})

	if err != nil {
		return nil, err
	}

	rows, err := book.NewStreamWriter(sheet)

	if err != nil {
		return nil, err
	}

	for index, width := range []float64{10, 30, 20, 24} {
		if err := rows.SetColWidth(index+1, index+1, width); err != nil {
			return nil, err
		}
	}

	if err := rows.SetRow("A1", []any{"ID", "Имя", "Телефон", "Дата создания"}, excelize.RowOpts{StyleID: style}); err != nil {
		return nil, err
	}

	upperBound, err := repo.ExportUpperBound(ctx)

	if err != nil {
		return nil, err
	}

	var afterID int32
	rowNumber := 2

	for afterID < upperBound {
		batch, err := repo.ExportBatch(ctx, afterID, upperBound)
		if err != nil {
			return nil, err
		}

		if len(batch) == 0 {
			break
		}

		for _, contact := range batch {
			cell, err := excelize.CoordinatesToCellName(1, rowNumber)
			if err != nil {
				return nil, err
			}

			date := contact.CreatedAt.In(exportLocation).Format("02.01.2006, 15:04:05")
			if err := rows.SetRow(cell, []any{contact.ID, contact.Name, contact.Phone, date}); err != nil {
				return nil, err
			}

			afterID = contact.ID
			rowNumber++
		}
	}

	if err := rows.Flush(); err != nil {
		return nil, err
	}

	return book.WriteToBuffer()
}
